package ui

import (
	"context"
	"testing"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"
)

// clicking another row must repaint the inspector, not only change the
// selected row and the model fields behind it.
func TestInspectorFollowsRowClick(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	first, err := h.app.Library.Save(ctx, service.Draft{Type: domain.TypeURL, URL: "https://example.com/first", Name: "甲"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := h.app.Library.Save(ctx, service.Draft{Type: domain.TypeURL, URL: "https://example.com/second", Name: "乙"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.app.Library.Edit(ctx, first.Resource.ID, "甲", "第一条备注"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.app.Library.Edit(ctx, second.Resource.ID, "乙", "第二条备注"); err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	waitIdle(t, h)

	if err := h.tester.Click("甲"); err != nil {
		t.Fatalf("点击第一条：%v", err)
	}
	waitIdle(t, h)
	if h.app.Detail == nil || h.app.Detail.ID != first.Resource.ID {
		t.Fatalf("第一次点击后详情不是 first：%+v", h.app.Detail)
	}
	if !h.tester.HasText("第一条备注") {
		t.Fatalf("检查器没有显示第一条记录：%q", h.tester.Texts())
	}

	if err := h.tester.Click("乙"); err != nil {
		t.Fatalf("点击第二条：%v", err)
	}
	waitIdle(t, h)
	if h.app.Detail == nil || h.app.Detail.ID != second.Resource.ID {
		t.Fatalf("第二次点击后详情不是 second：%+v", h.app.Detail)
	}
	texts := h.tester.Texts()
	if !hasText(texts, "第二条备注") {
		t.Errorf("点击第二条后检查器仍显示旧内容：%q", texts)
	}
	if hasText(texts, "第一条备注") {
		t.Errorf("点击第二条后检查器仍显示第一条记录：%q", texts)
	}
}
