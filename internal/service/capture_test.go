package service

import (
	"context"
	"errors"
	"github.com/wyl001/larder/internal/domain"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSaveWebsiteCapturesTitleAndIcon(t *testing.T) {
	ctx := context.Background()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/favicon.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte("png"))
		default:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte(`<!doctype html><html><head>
				<title>  Larder 文档  </title>
				<link rel="icon" href="/favicon.png" type="image/png">
				</head><body>hello</body></html>`))
		}
	}))
	defer page.Close()

	lib, _ := newLibrary(t)
	saved, err := lib.SaveWebsite(ctx, Draft{Type: domain.TypeURL, URL: page.URL + "/docs"})
	if err != nil {
		t.Fatal(err)
	}
	if !saved.Created {
		t.Fatalf("保存网址没有创建记录：%+v", saved)
	}
	if saved.Resource.Name != "Larder 文档" {
		t.Errorf("标题为 %q，预期页面标题", saved.Resource.Name)
	}
	meta, err := lib.WebMetadata(ctx, saved.Resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Title != "Larder 文档" || meta.Icon != page.URL+"/favicon.png" {
		t.Errorf("页面元数据为 %+v，预期标题与解析后的图标地址", meta)
	}
	// The saved title is searchable like any other name.
	pageResults, err := lib.Search(ctx, domain.Query{Keyword: "文档"})
	if err != nil {
		t.Fatal(err)
	}
	if len(pageResults.Resources) != 1 || pageResults.Resources[0].ID != saved.Resource.ID {
		t.Errorf("页面标题不可搜索：%+v", pageResults.Resources)
	}

	// The user's own title wins; the page still contributes its icon.
	second, err := lib.SaveWebsite(ctx, Draft{Type: domain.TypeURL, URL: page.URL + "/manual", Name: "我的标题"})
	if err != nil {
		t.Fatal(err)
	}
	if second.Resource.Name != "我的标题" {
		t.Errorf("用户标题被页面标题覆盖：%q", second.Resource.Name)
	}
	if meta, err := lib.WebMetadata(ctx, second.Resource.ID); err != nil || meta.Icon != page.URL+"/favicon.png" {
		t.Errorf("页面图标为 %+v, %v", meta, err)
	}
}

func TestSaveWebsiteDegradesWhenOfflineOrSlow(t *testing.T) {
	ctx := context.Background()
	lib, _ := newLibrary(t)

	// Offline: the page cannot be reached. The address is still saved, with
	// the address itself as its title and no page metadata.
	lib.now = func() time.Time { return time.UnixMilli(1_700_000_000_000).UTC() }
	offline, err := lib.SaveWebsite(ctx, Draft{Type: domain.TypeURL, URL: "http://127.0.0.1:1/unreachable"})
	if err != nil {
		t.Fatalf("离线时保存失败：%v", err)
	}
	if !offline.Created || offline.Resource.Name != "http://127.0.0.1:1/unreachable" {
		t.Errorf("离线时降级不正确：%+v", offline)
	}
	if meta, err := lib.WebMetadata(ctx, offline.Resource.ID); err != nil || meta.Title != "" || meta.Icon != "" {
		t.Errorf("离线时应无页面元数据：%+v, %v", meta, err)
	}

	// A slow page must not block saving beyond the bound. A handler that
	// never answers is abandoned once the capture timeout passes.
	block := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-block:
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	defer close(block)
	previous := captureTimeout
	captureTimeout = 120 * time.Millisecond
	defer func() { captureTimeout = previous }()
	started := time.Now()
	slowResult, err := lib.SaveWebsite(ctx, Draft{Type: domain.TypeURL, URL: slow.URL + "/slow"})
	if err != nil {
		t.Fatalf("慢页面导致保存失败：%v", err)
	}
	if time.Since(started) > 2*time.Second {
		t.Errorf("慢页面阻塞保存 %v", time.Since(started))
	}
	if !slowResult.Created || slowResult.Resource.Name != slow.URL+"/slow" {
		t.Errorf("慢页面降级不正确：%+v", slowResult)
	}

	// A page with a title but no icon keeps the title.
	noIcon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>只有标题</title>`))
	}))
	defer noIcon.Close()
	result, err := lib.SaveWebsite(ctx, Draft{Type: domain.TypeURL, URL: noIcon.URL})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resource.Name != "只有标题" {
		t.Errorf("无图标页面标题为 %q", result.Resource.Name)
	}
	if meta, _ := lib.WebMetadata(ctx, result.Resource.ID); meta.Title != "只有标题" || meta.Icon != "" {
		t.Errorf("无图标页面元数据为 %+v", meta)
	}

	// A page that is not HTML at all (an image, a JSON API) is saved as the
	// address alone.
	jsonPage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"title":"not html"}`))
	}))
	defer jsonPage.Close()
	third, err := lib.SaveWebsite(ctx, Draft{Type: domain.TypeURL, URL: jsonPage.URL})
	if err != nil {
		t.Fatalf("非 HTML 页面导致保存失败：%v", err)
	}
	if third.Resource.Name != jsonPage.URL {
		t.Errorf("非 HTML 页面标题为 %q", third.Resource.Name)
	}

	// Saving the same address again shows the captured page: it does not
	// fetch it or create a duplicate.
	again, err := lib.SaveWebsite(ctx, Draft{Type: domain.TypeURL, URL: result.Resource.URI})
	if err != nil {
		t.Fatal(err)
	}
	if again.Created || again.Resource.ID != result.Resource.ID || again.Resource.Name != "只有标题" {
		t.Errorf("重复保存没有复用原记录：%+v", again)
	}

	// A Git repository is saved as the address alone as well: its page is
	// not a website title.
	repo, err := lib.SaveWebsite(ctx, Draft{Type: domain.TypeGitRepo, URL: noIcon.URL + "/repo.git"})
	if err != nil {
		t.Fatal(err)
	}
	if repo.Resource.Name != noIcon.URL+"/repo.git" {
		t.Errorf("Git 仓库标题为 %q，预期地址本身", repo.Resource.Name)
	}
}

func TestParsePageMetaResolvesIcons(t *testing.T) {
	cases := []struct {
		name string
		body string
		base string
		want PageMeta
	}{
		{"relative icon", `<title>站点</title><link rel="shortcut icon" href="static/favicon.ico">`,
			"https://example.com/a/page", PageMeta{"站点", "https://example.com/a/static/favicon.ico"}},
		{"no title no icon", `<p>nothing</p>`, "https://example.com/", PageMeta{}},
		{"first icon wins", `<link rel="icon" href="/one.png"><link rel="icon" href="/two.png">`,
			"https://example.com/", PageMeta{"", "https://example.com/one.png"}},
		{"whitespace in title folds", `<title> a 
		 b </title>`, "https://example.com/", PageMeta{"a b", ""}},
	}
	for _, tc := range cases {
		if got := parsePageMeta([]byte(tc.body), tc.base); got != tc.want {
			t.Errorf("%s：得到 %+v，预期 %+v", tc.name, got, tc.want)
		}
	}
}

func TestSaveDroppedPathsAreClassifiedWithoutTouchingFiles(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	file := filepath.Join(dir, "普通文件.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(dir, "文件夹")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	results, failures := lib.SaveDropped(ctx, []string{file, folder, ""})
	if len(results) != 2 || len(failures) != 0 {
		t.Fatalf("拖入结果：%+v / %v", results, failures)
	}
	if results[0].Resource.Type != domain.TypeFile || results[1].Resource.Type != domain.TypeFolder {
		t.Errorf("拖入类型不正确：%+v / %+v", results[0].Resource, results[1].Resource)
	}
	for _, result := range results {
		if result.Resource.Name == "" {
			t.Errorf("拖入记录没有名称：%+v", result)
		}
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("拖入改动了原始文件：%v", err)
	}
	// Dropping the same path again reuses the record.
	again, _ := lib.SaveDropped(ctx, []string{file})
	if len(again) != 1 || again[0].Created {
		t.Errorf("重复拖入创建了重复记录：%+v", again)
	}
}

func TestSaveDroppedSavesEveryValidPathAndNamesWhatItSkips(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	good := filepath.Join(dir, "好.txt")
	if err := os.WriteFile(good, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// One valid drop, one blank entry: blank entries are not paths and are
	// not counted as failures; the valid one is saved and counted.
	results, failures := lib.SaveDropped(ctx, []string{good, "  "})
	if len(results) != 1 || len(failures) != 0 || !results[0].Created {
		t.Fatalf("有效拖入：%d 条成功 %v", len(results), failures)
	}
	if message := DropSummary(results, failures); !strings.Contains(message, "已收藏 1 项") {
		t.Errorf("拖入提示为 %q", message)
	}
	// A failure is always named with its path and wrapped so a caller can
	// tell which drop it was; a failed batch does not stop the saved ones.
	path := filepath.Join(dir, "失败.txt")
	dropErr := &DropError{Path: path, Err: errors.New("没有权限")}
	if !strings.Contains(dropErr.Error(), path) || !errors.Is(dropErr, dropErr.Err) {
		t.Errorf("DropError 信息不正确：%v", dropErr)
	}
	message := DropSummary(results, []error{dropErr})
	if !strings.Contains(message, "1 项失败") || !strings.Contains(message, path) {
		t.Errorf("带失败的拖入提示为 %q", message)
	}
}
