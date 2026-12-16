package ui

import (
	"context"
	"testing"
	"time"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"
	"github.com/wyl001/larder/internal/store"
)

func TestSortMenuOrdersTheListAndKeepsTheSameRows(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	var saved []service.SaveResult
	for _, name := range []string{"Bravo", "alpha", "Charlie"} {
		result, err := h.app.Library.Save(ctx, service.Draft{
			Type: domain.TypeURL, URL: "https://example.com/" + name, Name: name,
		})
		if err != nil {
			t.Fatal(err)
		}
		saved = append(saved, result)
	}
	opened := time.Now().UTC().Add(-time.Minute)
	base := time.Now().UTC().Add(-time.Hour)
	if err := h.db.Access(ctx, func(session *store.Session) error {
		// Give the three saves distinct times: three clicks can land in the
		// same millisecond, and the default order then falls back to the
		// identifier, which is not what this test is about.
		for i, result := range saved {
			if _, err := session.Execute(`UPDATE resources SET created_at = ?2 WHERE id = ?1`,
				result.Resource.ID, base.Add(time.Duration(i)*time.Second).UnixMilli()); err != nil {
				return err
			}
		}
		return session.MarkOpened(saved[0].Resource.ID, opened)
	}); err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	waitIdle(t, h)

	// Newest saved first by default: the third save, then the second, then
	// the first.
	assertNames(t, h.app.Items, "Charlie", "alpha", "Bravo")

	h.chooseMenu(t, "排序：添加时间", "按名称")
	assertNames(t, h.app.Items, "alpha", "Bravo", "Charlie")

	h.chooseMenu(t, "排序：名称", "按最近访问")
	if len(h.app.Items) != 3 || h.app.Items[0].Name != "Bravo" {
		t.Fatalf("按最近访问排序不正确：%v", namesOf(h.app.Items))
	}
	if h.app.Items[1].Name != "Charlie" || h.app.Items[2].Name != "alpha" {
		t.Fatalf("最近访问后的未访问顺序不正确：%v", namesOf(h.app.Items))
	}

	h.chooseMenu(t, "排序：最近访问", "按添加时间")
	assertNames(t, h.app.Items, "Charlie", "alpha", "Bravo")
}

func TestCommonViewEntriesFilterAndTitleTheList(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	first, err := h.app.Library.Save(ctx, service.Draft{Type: domain.TypeURL, URL: "https://example.com/一", Name: "一"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := h.app.Library.Save(ctx, service.Draft{Type: domain.TypeURL, URL: "https://example.com/二", Name: "二"})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.db.Access(ctx, func(session *store.Session) error {
		if err := session.MarkOpened(first.Resource.ID, time.Now().UTC()); err != nil {
			return err
		}
		applied, err := session.UpdateStatus(second.Resource.ID, second.Resource.URI, second.Resource.UpdatedAt,
			domain.StatusMissing, time.Now().UTC())
		if err != nil {
			return err
		}
		if !applied {
			t.Fatal("状态更新没有应用")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	waitIdle(t, h)

	h.app.chooseScope(domain.ScopeRecentOpened)
	waitIdle(t, h)
	assertNames(t, h.app.Items, "一")
	if !hasText(h.tester.Texts(), "最近访问") {
		t.Errorf("最近访问视图没有标题：%q", h.tester.Texts())
	}

	h.app.chooseScope(domain.ScopeRecentAdded)
	waitIdle(t, h)
	if len(h.app.Items) != 2 {
		t.Fatalf("最近收藏应显示两条：%v", namesOf(h.app.Items))
	}

	h.app.chooseScope(domain.ScopeMissing)
	waitIdle(t, h)
	assertNames(t, h.app.Items, "二")
	if !hasText(h.tester.Texts(), "失效文件") {
		t.Errorf("失效文件视图没有标题：%q", h.tester.Texts())
	}

	h.app.chooseNothing()
	waitIdle(t, h)
	if len(h.app.Items) != 2 {
		t.Fatalf("清除视图后没有回到全部资源：%v", namesOf(h.app.Items))
	}
}

func TestSortedPagingAddsEveryRowOnce(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	for _, name := range []string{"delta", "Alpha", "charlie", "Bravo"} {
		if _, err := h.app.Library.Save(ctx, service.Draft{
			Type: domain.TypeURL, URL: "https://example.com/" + name, Name: name,
		}); err != nil {
			t.Fatal(err)
		}
	}
	h.app.Query.Sort = domain.SortName
	h.app.Query.Limit = 2
	h.app.Reload()
	waitIdle(t, h)
	if len(h.app.Items) != 2 {
		t.Fatalf("第一页有 %d 条，预期 2", len(h.app.Items))
	}
	for h.app.More {
		h.clickFrame(t, "加载更多")
	}
	if len(h.app.Items) != 4 {
		t.Fatalf("分页后共 %d 条，预期 4：%v", len(h.app.Items), namesOf(h.app.Items))
	}
	assertNames(t, h.app.Items, "Alpha", "Bravo", "charlie", "delta")
	seen := map[string]bool{}
	for _, item := range h.app.Items {
		if seen[item.ID] {
			t.Fatalf("分页重复了记录 %s", item.ID)
		}
		seen[item.ID] = true
	}
}

func namesOf(items []domain.Resource) []string {
	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, item.Name)
	}
	return names
}

func assertNames(t *testing.T, items []domain.Resource, want ...string) {
	t.Helper()
	got := namesOf(items)
	if len(got) != len(want) {
		t.Fatalf("列表为 %v，预期 %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("列表为 %v，预期 %v", got, want)
		}
	}
}
