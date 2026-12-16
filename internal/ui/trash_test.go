package ui

import (
	"context"
	"errors"
	"testing"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"
)

func hasText(texts []string, want string) bool {
	for _, text := range texts {
		if text == want {
			return true
		}
	}
	return false
}

func TestDeleteGoesToTrashAndRestoreBringsItBack(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	saved, err := h.app.Library.Save(ctx, service.Draft{Type: domain.TypeURL, URL: "https://example.com/回收站"})
	if err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	waitIdle(t, h)
	for _, entry := range []string{"最近访问", "最近收藏", "失效文件", "回收站"} {
		if !hasText(h.tester.Texts(), entry) {
			t.Errorf("侧栏缺少视图 %q", entry)
		}
	}

	h.app.removeResource(saved.Resource.ID)
	waitIdle(t, h)
	if len(h.app.Items) != 0 {
		t.Fatalf("删除后普通列表仍有记录：%+v", h.app.Items)
	}
	if h.app.Counts.Trash != 1 {
		t.Fatalf("回收站计数 %d，预期 1", h.app.Counts.Trash)
	}

	h.app.chooseScope(domain.ScopeTrash)
	waitIdle(t, h)
	if len(h.app.Items) != 1 || h.app.Items[0].ID != saved.Resource.ID {
		t.Fatalf("回收站列表不正确：%+v", h.app.Items)
	}
	if h.app.Items[0].DeletedAt == nil {
		t.Errorf("回收站记录没有删除时间：%+v", h.app.Items[0])
	}

	// The context menu of a trashed row offers restore and the confirmed
	// permanent delete, not the ordinary actions.
	if err := h.tester.RightClick(saved.Resource.Name); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, h)
	menu := h.tester.Menu()
	for _, want := range []string{"恢复", "永久删除…"} {
		if !containsString(menu, want) {
			t.Errorf("回收站菜单缺少 %q：%v", want, menu)
		}
	}
	if err := h.tester.ChooseMenuItem("恢复"); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, h)
	if len(h.app.Items) != 0 {
		t.Fatalf("恢复后回收站仍有记录：%+v", h.app.Items)
	}
	h.app.chooseNothing()
	waitIdle(t, h)
	if len(h.app.Items) != 1 || h.app.Items[0].ID != saved.Resource.ID {
		t.Fatalf("恢复后普通列表不正确：%+v", h.app.Items)
	}
}

func TestPermanentDeleteNeedsConfirmation(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	saved, err := h.app.Library.Save(ctx, service.Draft{Type: domain.TypeURL, URL: "https://example.com/永久"})
	if err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	waitIdle(t, h)
	h.app.removeResource(saved.Resource.ID)
	waitIdle(t, h)
	h.app.chooseScope(domain.ScopeTrash)
	waitIdle(t, h)

	// Cancelling leaves the record in the bin.
	h.app.confirmPurge(saved.Resource.ID, saved.Resource.Name)
	h.tester.Frame()
	if !h.app.Purging.Peek() {
		t.Fatal("永久删除没有先确认")
	}
	h.clickFrame(t, "取消")
	if len(h.app.Items) != 1 {
		t.Fatalf("取消永久删除后记录不见了：%+v", h.app.Items)
	}

	h.app.confirmPurge(saved.Resource.ID, saved.Resource.Name)
	h.tester.Frame()
	h.clickFrame(t, "永久删除")
	if len(h.app.Items) != 0 {
		t.Fatalf("永久删除后回收站仍有记录：%+v", h.app.Items)
	}
	if _, err := h.app.Library.Get(ctx, saved.Resource.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("永久删除后仍能读到记录：%v", err)
	}
}

func TestEmptyTrashNeedsConfirmationAndRemovesOnlyTrash(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	var trashed []string
	for _, url := range []string{"https://example.com/甲", "https://example.com/乙"} {
		saved, err := h.app.Library.Save(ctx, service.Draft{Type: domain.TypeURL, URL: url})
		if err != nil {
			t.Fatal(err)
		}
		trashed = append(trashed, saved.Resource.ID)
	}
	kept, err := h.app.Library.Save(ctx, service.Draft{Type: domain.TypeURL, URL: "https://example.com/留下"})
	if err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	waitIdle(t, h)
	for _, id := range trashed {
		h.app.removeResource(id)
		waitIdle(t, h)
	}
	h.app.chooseScope(domain.ScopeTrash)
	waitIdle(t, h)
	if len(h.app.Items) != 2 {
		t.Fatalf("回收站准备失败：%+v", h.app.Items)
	}

	h.app.askEmptyTrash()
	h.tester.Frame()
	if !h.app.EmptyingTrash.Peek() {
		t.Fatal("清空回收站没有先确认")
	}
	h.clickFrame(t, "取消")
	if len(h.app.Items) != 2 {
		t.Fatalf("取消清空后记录不见了：%+v", h.app.Items)
	}

	h.app.askEmptyTrash()
	h.tester.Frame()
	h.clickFrame(t, "清空")
	waitIdle(t, h)
	if len(h.app.Items) != 0 || h.app.Counts.Trash != 0 {
		t.Fatalf("清空后回收站不为空：%+v（计数 %d）", h.app.Items, h.app.Counts.Trash)
	}
	for _, id := range trashed {
		if _, err := h.app.Library.Get(ctx, id); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("清空后仍能读到记录 %s：%v", id, err)
		}
	}
	if _, err := h.app.Library.Get(ctx, kept.Resource.ID); err != nil {
		t.Errorf("清空回收站影响了普通记录：%v", err)
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
