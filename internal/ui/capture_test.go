package ui

import (
	"context"
	"image"
	"image/color"
	_ "image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"

	goui "github.com/egoist/mygo/ui"
)

func TestMainWindowAcceptsDroppedFilesAndFolders(t *testing.T) {
	h := newHarness(t)
	file := h.writeFile(t, "拖入文件.txt")
	folder := filepath.Join(h.dir, "拖入文件夹")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	content, ok := h.tester.Find("Larder")
	if !ok {
		t.Fatalf("找不到主窗口约定：%q", h.tester.Texts())
	}
	if !h.tester.DropFiles(goui.Point{X: content.X + content.W/2, Y: content.Y + content.H/2}, file, folder) {
		t.Fatal("主窗口没有接收拖入的文件")
	}
	waitIdle(t, h)
	if len(h.app.Items) != 2 {
		t.Fatalf("拖入后列表为 %v", namesOf(h.app.Items))
	}
	kinds := map[string]bool{}
	for _, item := range h.app.Items {
		kinds[item.Name] = true
	}
	if !kinds["拖入文件.txt"] || !kinds["拖入文件夹"] {
		t.Errorf("拖入的条目不正确：%v", namesOf(h.app.Items))
	}
	foundFolder := false
	for _, item := range h.app.Items {
		if item.Name == "拖入文件夹" && item.Type == domain.TypeFolder {
			foundFolder = true
		}
	}
	if !foundFolder {
		t.Errorf("拖入的文件夹没有按文件夹收藏：%+v", h.app.Items)
	}
	if !strings.Contains(h.app.Notice.Peek(), "已收藏 2 项") {
		t.Errorf("拖入反馈为 %q", h.app.Notice.Peek())
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("拖入改动了原始文件：%v", err)
	}
	if _, err := os.Stat(folder); err != nil {
		t.Errorf("拖入改动了原始文件夹：%v", err)
	}
}

func TestQuickWindowAcceptsDroppedFile(t *testing.T) {
	h := newQuickHarness(t)
	file := filepath.Join(h.dir, "拖入.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	rect, ok := h.tester.Find("快速收藏")
	if !ok {
		t.Fatalf("找不到快速窗口：%q", h.tester.Texts())
	}
	if !h.tester.DropFiles(goui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2}, file) {
		t.Fatal("快速窗口没有接收拖入的文件")
	}
	h.settle(t)
	if h.quick.Type() != domain.TypeFile {
		t.Errorf("拖入文件后类型为 %s，预期文件", h.quick.Type())
	}
	if h.quick.Path() != file {
		t.Errorf("拖入文件后路径为 %q", h.quick.Path())
	}
	h.quick.save()
	h.settle(t)
	if h.hideCount() != 1 {
		t.Fatalf("拖入后保存没有收起窗口：%d", h.hideCount())
	}
	stored, err := h.quick.Library.Search(context.Background(), domain.Query{Keyword: "拖入.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Resources) != 1 || stored.Resources[0].Name != "拖入.txt" {
		t.Errorf("拖入后保存的记录不正确：%+v", stored.Resources)
	}
}

func TestQuickWindowAcceptsDroppedFolder(t *testing.T) {
	h := newQuickHarness(t)
	folder := filepath.Join(h.dir, "拖入目录")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	rect, _ := h.tester.Find("快速收藏")
	if !h.tester.DropFiles(goui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2}, folder) {
		t.Fatal("快速窗口没有接收拖入的文件夹")
	}
	h.settle(t)
	if h.quick.Type() != domain.TypeFolder || h.quick.Path() != folder {
		t.Errorf("拖入文件夹后为 %s %q", h.quick.Type(), h.quick.Path())
	}
	h.quick.save()
	h.settle(t)
	if h.hideCount() != 1 {
		t.Fatalf("保存没有收起窗口：%d", h.hideCount())
	}
}

func TestSavingAWebsiteCapturesTitleAndFallsBackOffline(t *testing.T) {
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<title>捕获的标题</title><link rel="icon" href="/favicon.ico">`))
	}))
	defer page.Close()

	h := newHarness(t)
	h.chooseMenu(t, "添加", "网址…")
	h.tester.Type(page.URL + "/page")
	h.clickFrame(t, "保存")
	waitIdle(t, h)
	page2, err := h.app.Library.Search(context.Background(), domain.Query{Keyword: "捕获的标题"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page2.Resources) != 1 {
		t.Fatalf("保存网址后没有以页面标题命名的记录：%v", namesOf(h.app.Items))
	}
	meta, err := h.app.Library.WebMetadata(context.Background(), page2.Resources[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Icon != page.URL+"/favicon.ico" {
		t.Errorf("图标地址为 %q", meta.Icon)
	}

	// Offline: the address is still saved, titled with the address itself.
	h.chooseMenu(t, "添加", "网址…")
	h.tester.Type("http://127.0.0.1:1/offline")
	h.clickFrame(t, "保存")
	waitIdle(t, h)
	if len(h.app.Items) != 2 {
		t.Fatalf("离线保存后列表为 %v", namesOf(h.app.Items))
	}
}

func TestInspectorShowsPageIconCapturedOnSave(t *testing.T) {
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/favicon.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write(tinyPNG)
		default:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte(`<title>带图标的页面</title><link rel="icon" href="/favicon.png">`))
		}
	}))
	defer page.Close()

	h := newHarness(t)
	var loaded []string
	h.app.LoadIcon = func(url string) (*goui.Bitmap, error) {
		loaded = append(loaded, url)
		img := image.NewRGBA(image.Rect(0, 0, 2, 2))
		img.Set(0, 0, color.RGBA{R: 255, A: 255})
		return goui.NewBitmap(img), nil
	}
	saved, err := h.app.Library.SaveWebsite(context.Background(), service.Draft{Type: domain.TypeURL, URL: page.URL + "/page"})
	if err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	waitIdle(t, h)
	if err := h.tester.Click("带图标的页面"); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, h)
	for range 3 {
		h.queue.drain()
		h.tester.Frame()
	}
	if len(loaded) != 1 || loaded[0] != page.URL+"/favicon.png" {
		t.Errorf("检查器加载的图标为 %v，预期保存时记录并解析后的地址", loaded)
	}
	// Showing the record again does not fetch the icon twice.
	_ = saved
	if err := h.tester.Click("带图标的页面"); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, h)
	if len(loaded) != 1 {
		t.Errorf("再次显示记录时重复加载图标：%v", loaded)
	}
}

// tinyPNG is a valid 1x1 PNG, enough for the server above to answer an icon
// request with an image.
var tinyPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9c, 0x62, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
	0x42, 0x60, 0x82,
}

func TestDroppedPathsAreSavedThroughTheQuickCaptureWindow(t *testing.T) {
	h := newQuickHarness(t)
	file := filepath.Join(h.dir, "拖入路径.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The drag path the window's drop target sees: the first item fills the
	// form, the user saves, and the second item is dropped again.
	rect, _ := h.tester.Find("快速收藏")
	if !h.tester.DropFiles(goui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2}, file) {
		t.Fatal("快速窗口没有接收拖入的文件")
	}
	h.settle(t)
	if h.quick.Path() != file {
		t.Fatalf("拖入路径为 %q", h.quick.Path())
	}
	h.quick.save()
	h.settle(t)
	if h.hideCount() != 1 {
		t.Fatalf("保存后没有收起：%d", h.hideCount())
	}
	// The same drop again reuses the record instead of duplicating it.
	if !h.tester.DropFiles(goui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2}, file) {
		t.Fatal("第二次拖入没有被接收")
	}
	h.settle(t)
	h.quick.save()
	h.settle(t)
	results, err := h.quick.Library.Search(context.Background(), domain.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if len(results.Resources) != 1 {
		t.Errorf("重复拖入产生了重复记录：%+v", results.Resources)
	}
}
