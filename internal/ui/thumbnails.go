package ui

import (
	"fmt"
	"image"
	_ "image/gif"  // image.DecodeConfig, the formats DecodeBitmapScaled reads
	_ "image/jpeg" // image.DecodeConfig
	_ "image/png"  // image.DecodeConfig
	"io"
	"os"
	"time"

	"github.com/wyl001/larder/internal/domain"

	"github.com/egoist/mygo/ui"
)

const (
	thumbConcurrent = 3
	thumbLimit      = 120
	// thumbBudget bounds the pixels the cache keeps, since a hundred large
	// previews would otherwise be a hundred megabytes. A grid card shows a
	// preview at about 370 pixels across on a 2x display, so 384 keeps it
	// sharp while holding fewer pixels than 512.
	thumbBudget  = 32 << 20
	thumbMaxSide = 384
	// A preview is drawn at 384 pixels a side, so a file far larger than a
	// normal photo buys nothing. The byte bound limits what is read; the
	// pixel bound limits what is decoded, which a small, highly compressed
	// image can make much larger.
	thumbMaxBytes  = 32 << 20
	thumbMaxPixels = 32_000_000
	// A picture above this many pixels is decoded at full size before being
	// shrunk (JPEG and GIF cannot stream a shrunken decode); only one such
	// decode runs at a time so the temporary pixels stay bounded.
	thumbLargePixels = 8_000_000
)

// largeThumbDecode is the slot a large picture takes while it decodes. Small
// previews decode three at a time; a full-size photo can cost over a hundred
// megabytes before it is shrunk, so a second one does not start until the
// first has let its pixels go.
var largeThumbDecode = make(chan struct{}, 1)

func holdDecodeSlot(pixels int64) func() {
	if pixels <= thumbLargePixels {
		return func() {}
	}
	largeThumbDecode <- struct{}{}
	return func() { <-largeThumbDecode }
}

type thumbnailState uint8

const (
	thumbQueued thumbnailState = iota + 1
	thumbLoading
	thumbReady
	thumbFailed
)

type thumbnailEntry struct {
	state     thumbnailState
	bitmap    *ui.Bitmap
	updatedAt time.Time
	usedAt    time.Time
}

type thumbnailRequest struct {
	id        string
	path      string
	updatedAt time.Time
}

// thumbnailCache owns decoded previews for the grid. It is touched only on
// the main thread; workers return a bitmap through App.Post.
type thumbnailCache struct {
	entries map[string]*thumbnailEntry
	queue   []thumbnailRequest
	active  int
	// byteBudget overrides thumbBudget when positive; tests use it to check
	// eviction without allocating full-size previews.
	byteBudget int64
}

// thumbSignal is the revision a grid cell follows for one record's preview.
// It is looked up while the view is built, so it is made there when missing,
// as the navigation's open signals are; a decode writes it from a posted task.
func (a *App) thumbSignal(id string) *ui.Signal[uint64] {
	if a.thumbs == nil {
		a.thumbs = map[string]*ui.Signal[uint64]{}
	}
	sig, ok := a.thumbs[id]
	if !ok {
		sig = ui.NewSignal[uint64](0)
		a.thumbs[id] = sig
	}
	return sig
}

// ensureThumbnail queues a preview for a visible image and returns the
// bitmap when it is ready. It never reads a file on the caller's thread.
func (a *App) ensureThumbnail(item domain.Resource) *ui.Bitmap {
	if item.Type != domain.TypeImage || item.Path == "" || item.Status == domain.StatusMissing {
		return nil
	}
	if a.Publish == nil {
		return nil
	}
	if a.Thumbs.entries == nil {
		a.Thumbs.entries = map[string]*thumbnailEntry{}
	}
	entry := a.Thumbs.entries[item.ID]
	if entry != nil && entry.updatedAt.Equal(item.UpdatedAt) {
		entry.usedAt = time.Now()
		if entry.state == thumbReady {
			return entry.bitmap
		}
		return nil
	}
	if entry != nil && entry.state == thumbLoading {
		// The record changed while its old image was decoding; the result is
		// checked against updatedAt and will be discarded.
	}
	now := time.Now()
	a.Thumbs.entries[item.ID] = &thumbnailEntry{
		state:     thumbQueued,
		updatedAt: item.UpdatedAt,
		usedAt:    now,
	}
	a.Thumbs.queue = append(a.Thumbs.queue, thumbnailRequest{
		id:        item.ID,
		path:      item.Path,
		updatedAt: item.UpdatedAt,
	})
	a.Thumbs.pump(a)
	return nil
}

func (c *thumbnailCache) pump(a *App) {
	for c.active < thumbConcurrent && len(c.queue) > 0 {
		req := c.queue[0]
		c.queue = c.queue[1:]
		entry := c.entries[req.id]
		if entry == nil || !entry.updatedAt.Equal(req.updatedAt) {
			continue
		}
		entry.state = thumbLoading
		c.active++
		go func(req thumbnailRequest) {
			var bitmap *ui.Bitmap
			var err error
			if a.LoadThumbnail != nil {
				bitmap, err = a.LoadThumbnail(req.path)
			} else {
				bitmap, err = loadThumbnailFile(req.path)
			}
			a.Post(func() {
				if !a.Alive() {
					return
				}
				c.active--
				if entry := c.entries[req.id]; entry != nil && entry.updatedAt.Equal(req.updatedAt) {
					if err != nil {
						entry.state = thumbFailed
						entry.bitmap = nil
					} else {
						entry.state = thumbReady
						entry.bitmap = bitmap
					}
					entry.usedAt = time.Now()
					// Only this record's cell follows the result: a preview
					// landing is not a change to the page.
					a.thumbSignal(req.id).Update(func(n uint64) uint64 { return n + 1 })
				}
				c.evict()
				c.pump(a)
			})
		}(req)
	}
}

func (c *thumbnailCache) budget() int64 {
	if c.byteBudget > 0 {
		return c.byteBudget
	}
	return thumbBudget
}

// bitmapBytes estimates what a decoded preview holds: its pixels and the
// halved levels MyGo keeps beside them as it draws smaller. A bitmap without
// a size (as tests inject) counts as zero.
func bitmapBytes(bitmap *ui.Bitmap) int64 {
	if bitmap == nil {
		return 0
	}
	w, h := bitmap.Size()
	if w <= 0 || h <= 0 {
		return 0
	}
	base := int64(w) * int64(h) * 4
	return base + base/3
}

func (c *thumbnailCache) memory() int64 {
	var total int64
	for _, entry := range c.entries {
		total += bitmapBytes(entry.bitmap)
	}
	return total
}

func (c *thumbnailCache) evict() {
	limit := c.budget()
	for len(c.entries) > thumbLimit || c.memory() > limit {
		var oldestID string
		var oldest time.Time
		for id, entry := range c.entries {
			if entry.state == thumbLoading || entry.state == thumbQueued {
				continue
			}
			if oldestID == "" || entry.usedAt.Before(oldest) {
				oldestID, oldest = id, entry.usedAt
			}
		}
		if oldestID == "" {
			return
		}
		delete(c.entries, oldestID)
	}
}

func (c *thumbnailCache) invalidate(id string) {
	if c.entries == nil {
		return
	}
	entry := c.entries[id]
	if entry == nil {
		return
	}
	if entry.state == thumbLoading {
		// The in-flight result is discarded through updatedAt; mark it failed
		// so a new request can replace the entry immediately.
		entry.state = thumbFailed
	}
	delete(c.entries, id)
}

// reset forgets the cached previews and queued requests. In-flight decodes
// still finish and find no entry to publish, so active stays as it is: the
// workers decrement it themselves.
func (c *thumbnailCache) reset() {
	c.entries = nil
	c.queue = nil
}

// loadThumbnailFile decodes a bounded image preview off the UI thread.
func loadThumbnailFile(path string) (*ui.Bitmap, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("图片路径是目录")
	}
	if info.Size() > thumbMaxBytes {
		return nil, fmt.Errorf("图片超过 %d MB", thumbMaxBytes>>20)
	}
	// Read the dimensions from the header before loading the file: a large
	// picture waits for its decode slot with nothing in memory.
	config, _, err := image.DecodeConfig(file)
	if err != nil {
		return nil, fmt.Errorf("读取图片尺寸：%w", err)
	}
	if config.Width <= 0 || config.Height <= 0 {
		return nil, fmt.Errorf("图片尺寸无效：%d×%d", config.Width, config.Height)
	}
	pixels := int64(config.Width) * int64(config.Height)
	if pixels > thumbMaxPixels {
		return nil, fmt.Errorf("图片超过 %d 万像素", thumbMaxPixels/10_000)
	}
	release := holdDecodeSlot(pixels)
	defer release()
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(file, thumbMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > thumbMaxBytes {
		return nil, fmt.Errorf("图片超过 %d MB", thumbMaxBytes>>20)
	}
	return ui.DecodeBitmapScaled(data, thumbMaxSide)
}
