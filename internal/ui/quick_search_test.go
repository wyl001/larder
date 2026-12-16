package ui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"
	"github.com/wyl001/larder/internal/store"

	goui "github.com/egoist/mygo/ui"
)

type searchHarness struct {
	search *QuickSearch
	queue  *updates
	tester *goui.Tester
	db     *store.Store
	hidden int
	opened []string
}

func newSearchHarness(t *testing.T) *searchHarness {
	t.Helper()
	database, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Error(err)
		}
	})
	queue := &updates{}
	h := &searchHarness{queue: queue, db: database}
	h.search = NewQuickSearch(service.New(database))
	h.search.Publish = queue.push
	h.search.Live = func() bool { return true }
	h.search.Context = context.Background()
	h.search.Hide = func() { h.hidden++ }
	h.search.OpenResult = func(ctx context.Context, id string) error {
		h.opened = append(h.opened, id)
		return h.db.Access(ctx, func(session *store.Session) error {
			return session.MarkOpened(id, time.Now())
		})
	}
	h.tester = goui.NewTester(h.search.View, 640, 560)
	t.Cleanup(func() {
		if u := h.tester.Untracked(); len(u) > 0 {
			t.Errorf("视图正文里读到的信号不会被跟随：%v", u)
		}
		if w := h.tester.OwnedWrites(); len(w) > 0 {
			t.Errorf("视图正文或在 effect 里写信号：%v", w)
		}
	})
	h.settle(t)
	return h
}

// settle drains publications and runs frames until the search has no work,
// advancing the typing pause as the real clock would.
func (h *searchHarness) settle(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	idle := 0
	for {
		h.queue.drain()
		if h.search.Searching.Peek() {
			idle = 0
			if time.Now().After(deadline) {
				t.Fatal("快速搜索的后台查询没有完成")
			}
			time.Sleep(2 * time.Millisecond)
			continue
		}
		if strings.TrimSpace(h.search.Keyword.Peek()) != h.search.keywordSeen {
			h.tester.Advance(queryPause)
			continue
		}
		h.tester.Frame()
		h.queue.drain()
		if h.search.Searching.Peek() || strings.TrimSpace(h.search.Keyword.Peek()) != h.search.keywordSeen {
			idle = 0
			continue
		}
		idle++
		if idle >= 2 {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

func (h *searchHarness) typeInto(t *testing.T, text string) {
	t.Helper()
	if err := h.tester.Click("快速搜索关键词"); err != nil {
		t.Fatal(err)
	}
	h.tester.Type(text)
	h.settle(t)
}

func TestQuickSearchFindsSelectsAndOpens(t *testing.T) {
	h := newSearchHarness(t)
	ctx := context.Background()
	var ids []string
	for _, name := range []string{"会议记录", "预算表", "会议照片"} {
		result, err := h.search.Library.Save(ctx, service.Draft{
			Type: domain.TypeURL, URL: "https://example.com/" + name, Name: name,
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, result.Resource.ID)
	}
	// Distinct creation times make the result order the saves' order.
	base := time.Now().UTC().Add(-time.Hour)
	if err := h.db.Access(ctx, func(session *store.Session) error {
		for i, id := range ids {
			if _, err := session.Execute(`UPDATE resources SET created_at = ?2 WHERE id = ?1`,
				id, base.Add(time.Duration(i)*time.Second).UnixMilli()); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	h.typeInto(t, "会议")
	if len(h.search.Results) != 2 {
		t.Fatalf("搜索“会议”得到 %d 条，预期 2", len(h.search.Results))
	}
	for _, resource := range h.search.Results {
		if !strings.Contains(resource.Name, "会议") {
			t.Errorf("结果不含关键词：%+v", resource)
		}
	}
	// The first result is chosen, so Enter alone can open it.
	if h.search.Chosen.Peek() != h.search.Results[0].ID {
		t.Fatalf("初始选择 %q，预期第一条 %q", h.search.Chosen.Peek(), h.search.Results[0].ID)
	}

	// The keyboard moves the selection.
	h.tester.Key(0, goui.KeyDown)
	h.settle(t)
	if h.search.Chosen.Peek() != h.search.Results[1].ID {
		t.Fatalf("向下键后选择 %q，预期 %q", h.search.Chosen.Peek(), h.search.Results[1].ID)
	}
	h.tester.Key(0, goui.KeyUp)
	h.settle(t)
	if h.search.Chosen.Peek() != h.search.Results[0].ID {
		t.Fatalf("向上键后选择 %q，预期 %q", h.search.Chosen.Peek(), h.search.Results[0].ID)
	}

	var opened []string
	h.search.OnOpened = func(id, message string) { opened = append(opened, id+"|"+message) }
	h.tester.Key(0, goui.KeyEnter)
	h.settle(t)
	if h.hidden != 1 {
		t.Fatalf("打开后窗口隐藏 %d 次，预期 1", h.hidden)
	}
	if len(opened) != 1 || !strings.HasPrefix(opened[0], h.search.Results[0].ID+"|") {
		t.Fatalf("打开回调为 %v", opened)
	}
	if len(h.opened) != 1 || h.opened[0] != h.search.Results[0].ID {
		t.Errorf("打开的资源为 %v，预期 %q", h.opened, h.search.Results[0].ID)
	}
	if !strings.Contains(opened[0], "已打开") {
		t.Errorf("打开提示为 %q", opened[0])
	}
	stored, err := h.search.Library.Get(ctx, h.search.Results[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.OpenedAt == nil {
		t.Error("从搜索窗口打开没有记录访问时间")
	}

	// The search is the same literal, case-folded one the main window uses.
	if _, err := h.search.Library.Save(ctx, service.Draft{
		Type: domain.TypeURL, URL: "https://example.com/report", Name: "完成 100% 报告",
	}); err != nil {
		t.Fatal(err)
	}
	h.search.Keyword.Set("100%")
	h.settle(t)
	if len(h.search.Results) != 1 || h.search.Results[0].Name != "完成 100% 报告" {
		t.Fatalf("字面搜索“100%%”得到 %+v", h.search.Results)
	}
}

func TestQuickSearchEscapeHidesAndSharesTheLibrary(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	saved, err := h.app.Library.Save(ctx, service.Draft{
		Type: domain.TypeURL, URL: "https://example.com/共享", Name: "共享记录",
	})
	if err != nil {
		t.Fatal(err)
	}
	queue := &updates{}
	hidden := 0
	search := NewQuickSearch(h.app.Library)
	search.Publish = queue.push
	search.Live = func() bool { return true }
	search.Context = context.Background()
	search.Hide = func() { hidden++ }
	search.OpenResult = func(ctx context.Context, id string) error {
		return h.db.Access(ctx, func(session *store.Session) error {
			return session.MarkOpened(id, time.Now())
		})
	}
	search.OnOpened = func(id, message string) {
		h.app.Notice.Set(message)
		h.app.SelectResource(id)
		h.app.Reload()
	}
	sh := &searchHarness{search: search, queue: queue}
	tester := goui.NewTester(search.View, 640, 560)
	t.Cleanup(func() {
		if u := tester.Untracked(); len(u) > 0 {
			t.Errorf("视图正文里读到的信号不会被跟随：%v", u)
		}
	})
	sh.tester = tester
	sh.settle(t)

	// The record saved through the main window is already searchable here.
	if err := tester.Click("快速搜索关键词"); err != nil {
		t.Fatal(err)
	}
	tester.Type("共享")
	sh.settle(t)
	if len(search.Results) != 1 || search.Results[0].ID != saved.Resource.ID {
		t.Fatalf("搜索窗口没有读到主窗口的收藏：%+v", search.Results)
	}
	tester.Key(0, goui.KeyEnter)
	sh.settle(t)
	waitIdle(t, h)
	if hidden != 1 {
		t.Fatalf("打开后窗口隐藏 %d 次", hidden)
	}
	if !strings.Contains(h.app.Notice.Peek(), "已打开") {
		t.Errorf("主窗口提示为 %q", h.app.Notice.Peek())
	}
	if h.app.Detail == nil || h.app.Detail.ID != saved.Resource.ID {
		t.Errorf("主窗口没有选中打开的记录：%+v", h.app.Detail)
	}

	if err := tester.Focus("快速搜索关键词"); err != nil {
		t.Fatal(err)
	}
	// The search field's own Escape clears the text first, as the field in
	// the main window does; with it empty the next Escape closes the window.
	tester.Key(0, goui.KeyEscape)
	sh.settle(t)
	if search.Keyword.Peek() != "" {
		t.Fatalf("第一次 Escape 没有清空关键词：%q", search.Keyword.Peek())
	}
	tester.Key(0, goui.KeyEscape)
	sh.settle(t)
	if hidden != 2 {
		t.Errorf("Escape 后隐藏次数 %d，预期 2", hidden)
	}
}
