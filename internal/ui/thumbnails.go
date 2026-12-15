package ui

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"  // image.DecodeConfig, the formats DecodeBitmapScaled reads
	_ "image/jpeg" // image.DecodeConfig
	_ "image/png"  // image.DecodeConfig
	"os"
	"time"

	"github.com/wyl001/larder/internal/domain"

	"github.com/egoist/mygo/ui"
)

const (
	thumbConcurrent = 3
	thumbLimit      = 120
	thumbMaxSide    = 512
	// A preview is drawn at 512 pixels a side, so a file far larger than a
	// normal photo buys nothing and costs memory three decodes at a time. The
	// byte bound limits what is read; the pixel bound limits what is decoded,
	// which a small, highly compressed image can make much larger.
	thumbMaxBytes  = 32 << 20
	thumbMaxPixels = 32_000_000
)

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

func (c *thumbnailCache) evict() {
	for len(c.entries) > thumbLimit {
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

func (c *thumbnailCache) reset() {
	c.entries = nil
	c.queue = nil
	c.active = 0
}

// loadThumbnailFile decodes a bounded image preview off the UI thread.
func loadThumbnailFile(path string) (*ui.Bitmap, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("图片路径是目录")
	}
	if info.Size() > thumbMaxBytes {
		return nil, fmt.Errorf("图片超过 %d MB", thumbMaxBytes>>20)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("读取图片尺寸：%w", err)
	}
	if config.Width <= 0 || config.Height <= 0 {
		return nil, fmt.Errorf("图片尺寸无效：%d×%d", config.Width, config.Height)
	}
	if int64(config.Width)*int64(config.Height) > thumbMaxPixels {
		return nil, fmt.Errorf("图片超过 %d 万像素", thumbMaxPixels/10_000)
	}
	return ui.DecodeBitmapScaled(data, thumbMaxSide)
}
