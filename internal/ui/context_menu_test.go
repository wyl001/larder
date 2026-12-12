package ui

import (
	"context"
	"testing"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"
)

func TestResourceContextMenuSelectsClickedRowAndTargetsIt(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	first, err := h.app.Library.Save(ctx, service.Draft{Type: domain.TypeFile, Path: h.writeFile(t, "甲.txt")})
	if err != nil {
		t.Fatal(err)
	}
	second, err := h.app.Library.Save(ctx, service.Draft{Type: domain.TypeURL, URL: "https://example.com/乙"})
	if err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	waitIdle(t, h)
	if len(h.app.Items) != 2 {
		t.Fatalf("准备数据失败：%+v", h.app.Items)
	}

	if err := h.tester.RightClick(second.Resource.Name); err != nil {
		t.Fatalf("右键资源：%v", err)
	}
	waitIdle(t, h)
	if h.app.Chosen.Peek() != second.Resource.ID {
		t.Errorf("右键后选中 %q，预期 %q", h.app.Chosen.Peek(), second.Resource.ID)
	}
	if h.app.Detail == nil || h.app.Detail.ID != second.Resource.ID {
		t.Errorf("检查器没有跟随右键记录：%+v", h.app.Detail)
	}
	menu := h.tester.Menu()
	for _, want := range []string{"打开", "编辑…", "刷新状态", "删除"} {
		found := false
		for _, label := range menu {
			if label == want {
				found = true
			}
		}
		if !found {
			t.Errorf("右键菜单缺少 %q：%v", want, menu)
		}
	}
	for _, absent := range []string{"定位", "重新定位…"} {
		for _, label := range menu {
			if label == absent {
				t.Errorf("网页资源菜单不应有 %q：%v", absent, menu)
			}
		}
	}
	h.closeMenu(t)
	if len(h.app.Items) != 2 || h.app.Chosen.Peek() != second.Resource.ID {
		t.Errorf("关闭菜单改变了列表或选择：%+v", h.app.Items)
	}
	_ = first
}

func TestContextMenuEditUsesClickedResource(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	first, err := h.app.Library.Save(ctx, service.Draft{Type: domain.TypeFile, Path: h.writeFile(t, "先.txt")})
	if err != nil {
		t.Fatal(err)
	}
	second, err := h.app.Library.Save(ctx, service.Draft{Type: domain.TypeFile, Path: h.writeFile(t, "后.txt")})
	if err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	waitIdle(t, h)
	// Select first, then right-click second and edit: the dialog must start
	// from second, not from the detail that was already showing first.
	if err := h.tester.Click(first.Resource.Name); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, h)
	// The click and the detail read are separate frames; a window shows the
	// detail before the user can right-click another row.
	for range 2 {
		h.queue.drain()
		h.tester.Frame()
	}
	if h.app.Detail == nil || h.app.Detail.ID != first.Resource.ID {
		t.Fatalf("初始详情不是 first：%+v", h.app.Detail)
	}
	if err := h.tester.RightClick(second.Resource.Name); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, h)
	if err := h.tester.ChooseMenuItem("编辑…"); err != nil {
		t.Fatalf("选择编辑：%v（菜单：%v）", err, h.tester.Menu())
	}
	waitIdle(t, h)
	if !h.app.Editing.Peek() || h.app.EditTarget != second.Resource.ID {
		t.Fatalf("编辑目标为 %q，预期 %q", h.app.EditTarget, second.Resource.ID)
	}
	if h.app.EditName.Peek() != second.Resource.Name {
		t.Errorf("编辑名称来自旧记录：%q", h.app.EditName.Peek())
	}
	h.app.EditName.Set("右键改名")
	h.clickFrame(t, "保存")
	stored, err := h.app.Library.Get(ctx, second.Resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Name != "右键改名" {
		t.Errorf("右键编辑写错了记录：%+v", stored)
	}
	kept, err := h.app.Library.Get(ctx, first.Resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	if kept.Name != first.Resource.Name {
		t.Errorf("另一条记录被改动：%+v", kept)
	}
}

func TestLocalResourceContextMenuOffersReveal(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	item, err := h.app.Library.Save(ctx, service.Draft{Type: domain.TypeFile, Path: h.writeFile(t, "本地.txt")})
	if err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	waitIdle(t, h)
	if err := h.tester.RightClick(item.Resource.Name); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, h)
	menu := h.tester.Menu()
	for _, want := range []string{"打开", "定位", "编辑…", "刷新状态", "重新定位…", "删除"} {
		found := false
		for _, label := range menu {
			if label == want {
				found = true
			}
		}
		if !found {
			t.Errorf("本地资源菜单缺少 %q：%v", want, menu)
		}
	}
	if err := h.tester.ChooseMenuItem("删除"); err != nil {
		t.Fatal(err)
	}
	// A drawn menu runs its function again in the frame after the choice,
	// where Chosen reports it; the delete task then starts from that frame.
	for range 3 {
		h.tester.Frame()
		h.queue.drain()
	}
	waitIdle(t, h)
	if len(h.app.Items) != 0 {
		t.Errorf("右键删除没有生效：%+v", h.app.Items)
	}
}
