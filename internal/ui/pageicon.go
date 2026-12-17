package ui

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"time"

	"github.com/wyl001/larder/internal/domain"

	"github.com/egoist/mygo/ui"
)

// pageIcons holds decoded website icons, one per record, so the inspector does
// not fetch a site's icon twice. A site that does not answer leaves no entry:
// the inspector then shows the type tile as for any record without a preview.
type pageIcons struct {
	entries map[string]*pageIconEntry
}

type pageIconEntry struct {
	state  thumbnailState
	bitmap *ui.Bitmap
	usedAt time.Time
	// sig is the per-record revision a binding follows: a decoded icon bumps
	// only its own record, as a decoded grid preview does.
	sig *ui.Signal[uint64]
}

const (
	iconMaxBytes = 1 << 20
	iconTimeout  = 3 * time.Second
	// iconLimit bounds the decoded page icons kept after the inspector moved
	// to other records; browsing many websites must not keep every icon (and
	// its signal) forever.
	iconLimit = 64
)

// iconClient is shared so icon requests reuse connections instead of each
// loading a client of its own.
var iconClient = &http.Client{Timeout: iconTimeout}

// iconSignal is the revision a detail panel follows for one record's page
// icon. It is looked up while the view is built, so it is made there when
// missing, as the navigation's open signals are.
func (a *App) iconSignal(id string) *ui.Signal[uint64] {
	if a.Icons.entries == nil {
		a.Icons.entries = map[string]*pageIconEntry{}
	}
	entry, ok := a.Icons.entries[id]
	if !ok {
		entry = &pageIconEntry{sig: ui.NewSignal[uint64](0), usedAt: time.Now()}
		a.Icons.entries[id] = entry
		a.Icons.evict(id)
	} else {
		entry.usedAt = time.Now()
	}
	return entry.sig
}

// evict forgets the least recently shown icons while the cache holds more
// than iconLimit, skipping the entry on screen and those still loading.
func (c *pageIcons) evict(keep string) {
	for len(c.entries) > iconLimit {
		var oldestID string
		var oldest time.Time
		for id, entry := range c.entries {
			if id == keep || entry.state == thumbLoading {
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

// ensureIcon returns the decoded page icon of a web record once it is ready
// and queues its load on the first call. It never touches the network on the
// caller's thread.
func (a *App) ensureIcon(detail *domain.Resource) *ui.Bitmap {
	if detail.Type != domain.TypeURL || detail.URI == "" || a.Publish == nil {
		return nil
	}
	entry := a.Icons.entries[detail.ID]
	if entry == nil {
		// The entry is made by iconSignal while the panel is built; if the
		// panel was never built for this record there is nothing to show.
		return nil
	}
	entry.usedAt = time.Now()
	switch entry.state {
	case thumbReady:
		return entry.bitmap
	case thumbLoading:
		return nil
	case thumbFailed:
		return nil
	case thumbQueued:
		return nil
	}
	// Not loaded yet: the icon address is read from the stored metadata off
	// the UI thread, so the view never queries the library.
	entry.state = thumbLoading
	id := detail.ID
	go func() {
		meta, err := a.Library.WebMetadata(a.ctx(), id)
		var bitmap *ui.Bitmap
		if err == nil && meta.Icon != "" {
			bitmap, err = a.loadIcon(meta.Icon)
		} else if err == nil {
			err = fmt.Errorf("没有页面图标")
		}
		a.Post(func() {
			if !a.Alive() {
				return
			}
			if a.Icons.entries[id] != entry {
				// The entry was evicted while its icon was loading; dropping
				// the result keeps the cache bounded.
				return
			}
			if err != nil || bitmap == nil {
				entry.state = thumbFailed
				entry.bitmap = nil
			} else {
				entry.state = thumbReady
				entry.bitmap = bitmap
			}
			entry.usedAt = time.Now()
			entry.sig.Update(func(n uint64) uint64 { return n + 1 })
			a.Icons.evict(id)
		})
	}()
	return nil
}

// ctx is the window's lifetime, as the background tasks see it.
func (a *App) ctx() context.Context {
	if a.Context != nil {
		return a.Context
	}
	return context.Background()
}

// loadIcon fetches and decodes a page icon off the UI thread. The response is
// bounded, and any failure is the site being unreachable or the icon being
// unusable, which leaves the tile empty rather than failing anything.
func (a *App) loadIcon(url string) (*ui.Bitmap, error) {
	if a.LoadIcon != nil {
		return a.LoadIcon(url)
	}
	response, err := iconClient.Get(url)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("图标返回 HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, iconMaxBytes))
	if err != nil {
		return nil, err
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("读取图标：%w", err)
	}
	if config.Width <= 0 || config.Height <= 0 {
		return nil, fmt.Errorf("图标尺寸无效")
	}
	return ui.DecodeBitmapScaled(data, 128)
}
