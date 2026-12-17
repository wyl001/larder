package ui

import (
	"fmt"
	"testing"
)

// TestPageIconCacheIsBounded guards the icon cache: browsing many websites
// must not keep every decoded icon and its signal forever.
func TestPageIconCacheIsBounded(t *testing.T) {
	h := newHarness(t)
	for i := range iconLimit {
		h.app.iconSignal(fmt.Sprintf("r-%d", i))
	}
	// Touch the oldest so it is no longer the least recently used.
	h.app.iconSignal("r-0")
	h.app.iconSignal(fmt.Sprintf("r-%d", iconLimit))
	if got := len(h.app.Icons.entries); got != iconLimit {
		t.Fatalf("页面图标缓存 %d 项，预期 %d", got, iconLimit)
	}
	if _, ok := h.app.Icons.entries["r-0"]; !ok {
		t.Error("刚查看过的图标被淘汰")
	}
	if _, ok := h.app.Icons.entries["r-1"]; ok {
		t.Error("最久未查看的图标没有被淘汰")
	}
	if _, ok := h.app.Icons.entries[fmt.Sprintf("r-%d", iconLimit)]; !ok {
		t.Error("新查看的图标不在缓存里")
	}
}
