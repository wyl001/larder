package ui

import (
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"

	"github.com/egoist/mygo/ui"
)

func waitThumbnail(t *testing.T, h *harness, id string, want thumbnailState) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		h.queue.drain()
		if e := h.app.Thumbs.entries[id]; e != nil && e.state == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("缩略图状态没有到达 %d：%+v", want, h.app.Thumbs.entries[id])
		}
		time.Sleep(time.Millisecond)
	}
}

func TestThumbnailLoadsOnceAndCaches(t *testing.T) {
	h := newHarness(t)
	path := filepath.Join(h.dir, "预览.png")
	if err := os.WriteFile(path, []byte("not a real png"), 0o600); err != nil {
		t.Fatal(err)
	}
	var loads int
	h.app.LoadThumbnail = func(p string) (*ui.Bitmap, error) {
		loads++
		return &ui.Bitmap{}, nil
	}
	result, err := h.app.Library.Save(context.Background(), service.Draft{Type: domain.TypeImage, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	waitIdle(t, h)
	item, err := h.app.Library.Get(context.Background(), result.Resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := h.app.ensureThumbnail(item); got != nil {
		t.Fatal("首帧就返回了缩略图")
	}
	waitThumbnail(t, h, item.ID, thumbReady)
	if got := h.app.ensureThumbnail(item); got == nil {
		t.Fatal("缩略图没有加载")
	}
	if loads != 1 {
		t.Fatalf("加载了 %d 次，预期 1", loads)
	}
	a := h.app.ensureThumbnail(item)
	b := h.app.ensureThumbnail(item)
	if a != b {
		t.Error("缓存没有返回同一个位图")
	}
}

func TestThumbnailFailureDoesNotChangeStatus(t *testing.T) {
	h := newHarness(t)
	path := filepath.Join(h.dir, "坏图.png")
	if err := os.WriteFile(path, []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.LoadThumbnail = func(string) (*ui.Bitmap, error) {
		return nil, os.ErrInvalid
	}
	result, err := h.app.Library.Save(context.Background(), service.Draft{Type: domain.TypeImage, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	waitIdle(t, h)
	item, err := h.app.Library.Get(context.Background(), result.Resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	h.app.ensureThumbnail(item)
	waitThumbnail(t, h, item.ID, thumbFailed)
	e := h.app.Thumbs.entries[item.ID]
	if e == nil || e.state != thumbFailed {
		t.Fatalf("失败没有记录：%+v", e)
	}
	if item.Status != domain.StatusUnknown {
		t.Errorf("缩略图失败改变了资源状态：%s", item.Status)
	}
}

func TestThumbnailInvalidatedOnRefresh(t *testing.T) {
	h := newHarness(t)
	path := filepath.Join(h.dir, "刷新.png")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.LoadThumbnail = func(string) (*ui.Bitmap, error) { return &ui.Bitmap{}, nil }
	result, err := h.app.Library.Save(context.Background(), service.Draft{Type: domain.TypeImage, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	item, err := h.app.Library.Get(context.Background(), result.Resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	h.app.ensureThumbnail(item)
	waitThumbnail(t, h, item.ID, thumbReady)
	h.app.Thumbs.invalidate(item.ID)
	if h.app.Thumbs.entries[item.ID] != nil {
		t.Error("失效后仍保留缓存")
	}
}

// TestThumbnailDecodeDoesNotRepublishThePage guards the grid's cost: a decoded
// preview belongs to one record, so it bumps that record's own revision and
// leaves the page's model revision alone.
func TestThumbnailDecodeDoesNotRepublishThePage(t *testing.T) {
	h := newHarness(t)
	path := filepath.Join(h.dir, "单格.png")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.LoadThumbnail = func(string) (*ui.Bitmap, error) { return &ui.Bitmap{}, nil }
	result, err := h.app.Library.Save(context.Background(), service.Draft{Type: domain.TypeImage, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	waitIdle(t, h)
	item, err := h.app.Library.Get(context.Background(), result.Resource.ID)
	if err != nil {
		t.Fatal(err)
	}

	before := h.app.Rev.Peek()
	h.app.ensureThumbnail(item)
	waitThumbnail(t, h, item.ID, thumbReady)
	if got := h.app.Rev.Peek(); got != before {
		t.Errorf("缩略图解码发布了整页（Rev %d → %d）", before, got)
	}
	if h.app.thumbSignal(item.ID).Peek() == 0 {
		t.Error("缩略图解码没有发布该记录自己的信号")
	}
}

// TestThumbnailRejectsTooManyPixels guards the decode bound: a small file can
// describe a picture whose pixels would cost far more than its bytes, so the
// dimensions are checked before decoding.
func TestThumbnailRejectsTooManyPixels(t *testing.T) {
	path := filepath.Join(t.TempDir(), "巨大.png")
	if err := os.WriteFile(path, hugePNGHeader(20000, 20000), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadThumbnailFile(path); err == nil {
		t.Fatal("超出像素上限的图片没有被拒绝")
	}
}

// hugePNGHeader is a PNG header declaring a picture of the given size: enough
// for image.DecodeConfig, without the pixels a decoder would allocate.
func hugePNGHeader(width, height uint32) []byte {
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], width)
	binary.BigEndian.PutUint32(ihdr[4:8], height)
	ihdr[8] = 8 // bit depth
	ihdr[9] = 6 // truecolour with alpha
	crc := crc32.ChecksumIEEE(append([]byte("IHDR"), ihdr...))
	data := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	data = binary.BigEndian.AppendUint32(data, uint32(len(ihdr)))
	data = append(data, "IHDR"...)
	data = append(data, ihdr...)
	return binary.BigEndian.AppendUint32(data, crc)
}

// TestThumbnailCacheRespectsByteBudget guards the memory bound: even under
// the entry count limit, the decoded previews kept must fit the byte budget.
func TestThumbnailCacheRespectsByteBudget(t *testing.T) {
	h := newHarness(t)
	// 100×100 RGBA holds 40 KB, about 53 KB with the halved levels: a
	// 120 KB budget keeps two previews and not three.
	h.app.Thumbs.byteBudget = 120 << 10
	h.app.LoadThumbnail = func(string) (*ui.Bitmap, error) {
		return ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 100, 100))), nil
	}
	for i, id := range []string{"img-1", "img-2", "img-3", "img-4"} {
		item := domain.Resource{
			ID: id, Type: domain.TypeImage,
			Path: filepath.Join(h.dir, fmt.Sprintf("%d.png", i)),
		}
		h.app.ensureThumbnail(item)
		waitThumbnail(t, h, id, thumbReady)
		time.Sleep(time.Millisecond)
	}
	if got := len(h.app.Thumbs.entries); got != 2 {
		t.Fatalf("字节预算下缓存 %d 张，预期 2", got)
	}
	for _, id := range []string{"img-3", "img-4"} {
		if h.app.Thumbs.entries[id] == nil {
			t.Errorf("最近使用的 %q 被淘汰", id)
		}
	}
	if h.app.Thumbs.entries["img-1"] != nil {
		t.Error("最旧的 img-1 没有被淘汰")
	}
}

// TestLeavingGridViewReleasesThumbnails guards the view switch: previews are
// only drawn in the grid, so switching to the list lets their pixels go.
func TestLeavingGridViewReleasesThumbnails(t *testing.T) {
	h := newHarness(t)
	path := filepath.Join(h.dir, "切换预览.png")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	var loads int
	h.app.LoadThumbnail = func(string) (*ui.Bitmap, error) {
		loads++
		return ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 100, 100))), nil
	}
	result, err := h.app.Library.Save(context.Background(), service.Draft{Type: domain.TypeImage, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	waitIdle(t, h)
	h.clickFrame(t, "网格视图")
	waitThumbnail(t, h, result.Resource.ID, thumbReady)
	h.clickFrame(t, "列表视图")
	if len(h.app.Thumbs.entries) != 0 || h.app.thumbs != nil {
		t.Fatalf("切回列表后仍保留缩略图缓存：%d 张", len(h.app.Thumbs.entries))
	}
	if loads == 0 {
		t.Error("网格没有加载可见缩略图")
	}
}
