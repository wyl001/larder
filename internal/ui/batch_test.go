package ui

import (
	"context"
	"strings"
	"testing"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"

	goui "github.com/egoist/mygo/ui"
)

func (h *harness) selectWithCmd(t *testing.T, name string) {
	t.Helper()
	h.tester.HoldModifiers(goui.Cmd)
	if err := h.tester.Click(name); err != nil {
		h.tester.HoldModifiers(0)
		t.Fatalf("选择 %q：%v", name, err)
	}
	h.tester.HoldModifiers(0)
	waitIdle(t, h)
}

func TestListAndGridMultiSelectFeedBatchActions(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	var ids []string
	for _, name := range []string{"甲", "乙", "丙"} {
		saved, err := h.app.Library.Save(ctx, service.Draft{
			Type: domain.TypeURL, URL: "https://example.com/" + name, Name: name,
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, saved.Resource.ID)
	}
	collection, err := h.app.Library.CreateCollection(ctx, "", "批集合")
	if err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	waitIdle(t, h)

	h.selectWithCmd(t, "甲")
	h.selectWithCmd(t, "乙")
	if got := h.app.Selected.PeekLen(); got != 2 {
		t.Fatalf("列表多选 %d 项，预期 2", got)
	}
	if !hasText(h.tester.Texts(), "已选择 2 项") {
		t.Errorf("批量操作栏没有显示选择数：%q", h.tester.Texts())
	}

	// The grid chooses several too, and the selection survives the switch.
	h.app.toggleViewMode(ViewModeGrid)
	waitIdle(t, h)
	h.selectWithCmd(t, "丙")
	if got := h.app.Selected.PeekLen(); got != 3 {
		t.Fatalf("网格多选 %d 项，预期 3", got)
	}
	h.app.toggleViewMode(ViewModeList)
	waitIdle(t, h)
	if got := h.app.Selected.PeekLen(); got != 3 {
		t.Fatalf("切换视图后选择为 %d 项，预期 3", got)
	}

	// Batch tags: every chosen record gets the tag.
	h.clickFrame(t, "分配标签…")
	h.app.TagDraft.Set([]string{"批量标签"})
	h.clickFrame(t, "保存")
	if !strings.Contains(h.app.Notice.Peek(), "批量分配标签") {
		t.Errorf("批量标签反馈为 %q", h.app.Notice.Peek())
	}
	for _, id := range ids {
		tags, err := h.app.Library.TagsOf(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, tag := range tags {
			if tag.Name == "批量标签" {
				found = true
			}
		}
		if !found {
			t.Errorf("记录 %s 没有批量标签：%+v", id, tags)
		}
	}

	// Batch collections: every chosen record joins the collection.
	h.clickFrame(t, "分配集合…")
	h.clickFrame(t, "批集合")
	h.clickFrame(t, "保存")
	if !strings.Contains(h.app.Notice.Peek(), "批量分配集合") {
		t.Errorf("批量集合反馈为 %q", h.app.Notice.Peek())
	}
	for _, id := range ids {
		members, err := h.app.Library.CollectionsOf(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if len(members) != 1 || members[0].ID != collection.ID {
			t.Errorf("记录 %s 的批量集合为 %+v", id, members)
		}
	}

	// Batch refresh reports one result for the whole selection.
	h.clickFrame(t, "刷新状态")
	if !strings.Contains(h.app.Notice.Peek(), "批量刷新状态") {
		t.Errorf("批量刷新反馈为 %q", h.app.Notice.Peek())
	}

	// Batch delete moves every chosen record to the recycle bin.
	h.clickFrame(t, "移入回收站")
	waitIdle(t, h)
	if len(h.app.Items) != 0 {
		t.Fatalf("批量删除后列表为 %v", namesOf(h.app.Items))
	}
	if h.app.Selected.PeekLen() != 0 {
		t.Errorf("批量删除后选择没有清空：%d", h.app.Selected.PeekLen())
	}
	if h.app.Counts.Trash != 3 {
		t.Errorf("批量删除后回收站计数 %d，预期 3", h.app.Counts.Trash)
	}
	for _, id := range ids {
		resource, err := h.app.Library.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if resource.DeletedAt == nil {
			t.Errorf("批量删除没有把 %s 放进回收站", id)
		}
	}
}
