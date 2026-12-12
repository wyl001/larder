package ui

import (
	"testing"

	"github.com/wyl001/larder/internal/domain"
)

func TestListGridToggleKeepsQueryAndSelection(t *testing.T) {
	h := newHarness(t)
	h.addNamedFile(t, "切换甲.txt")
	h.addNamedFile(t, "切换乙.txt")
	h.app.Reload()
	waitIdle(t, h)
	h.typeSearch(t, "切换")
	if len(h.app.Items) != 2 {
		t.Fatalf("准备搜索失败：%+v", h.app.Items)
	}
	target := h.app.Items[0].ID
	h.app.selectResource(target)
	waitIdle(t, h)

	h.clickFrame(t, "网格视图")
	if h.app.ViewMode.Peek() != ViewModeGrid {
		t.Fatalf("没有切到网格：%v", h.app.ViewMode.Peek())
	}
	if h.app.Query.Keyword != "切换" || len(h.app.Items) != 2 {
		t.Fatalf("切换视图改变了查询：%+v items=%d", h.app.Query, len(h.app.Items))
	}
	if h.app.Chosen.Peek() != target {
		t.Errorf("切换视图改变了选中：%q，预期 %q", h.app.Chosen.Peek(), target)
	}
	if !h.tester.HasText("切换甲.txt") || !h.tester.HasText("切换乙.txt") {
		t.Errorf("网格没有显示记录：%q", h.tester.Texts())
	}

	h.clickFrame(t, "列表视图")
	if h.app.ViewMode.Peek() != ViewModeList {
		t.Fatalf("没有切回列表：%v", h.app.ViewMode.Peek())
	}
	if h.app.Query.Keyword != "切换" || h.app.Chosen.Peek() != target {
		t.Errorf("切回列表后状态丢失：%+v chosen=%q", h.app.Query, h.app.Chosen.Peek())
	}
}

func TestNavigationCountsMatchLibrary(t *testing.T) {
	h := newHarness(t)
	h.addNamedFile(t, "计数甲.txt")
	h.addNamedFile(t, "计数乙.txt")
	h.app.Reload()
	waitIdle(t, h)
	if h.app.Counts.Total != 2 {
		t.Errorf("总数 %d，预期 2", h.app.Counts.Total)
	}
	if h.app.Counts.ByType[domain.TypeFile] != 2 {
		t.Errorf("文件计数 %d，预期 2", h.app.Counts.ByType[domain.TypeFile])
	}
}

func TestFilterChipRemovesOneDimension(t *testing.T) {
	h := newHarness(t)
	h.addNamedFile(t, "筛选甲.txt")
	h.app.Reload()
	waitIdle(t, h)
	h.chooseFilter(t, "类型筛选", "文件")
	if h.app.Query.Type != domain.TypeFile {
		t.Fatalf("类型筛选没有生效：%+v", h.app.Query)
	}
	h.clickFrame(t, "移除类型筛选")
	if h.app.Query.Type != "" || len(h.app.Items) != 1 {
		t.Fatalf("移除筛选失败：%+v items=%+v", h.app.Query, h.app.Items)
	}
}
