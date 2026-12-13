package ui

import (
	"fmt"
	"math"
	"slices"
	"testing"

	goui "github.com/egoist/mygo/ui"
)

// TestListRowsAlignLeft pins the list to the left edge of the work area. A
// row is as wide as the list, so its content begins after the row's padding
// and the type tile whatever the name's length: centring the row's parts (as
// a row styled with s.Align(s.Center) alone does) pushed short names into
// the middle of the page.
func TestListRowsAlignLeft(t *testing.T) {
	h := newHarness(t)
	h.addNamedFile(t, "短.txt")
	h.addNamedFile(t, "一个名字明显更长的截图文件.txt")
	h.app.Reload()
	waitIdle(t, h)
	h.tester.Frame()

	const (
		rowPadding = 10 // listRowStyle's horizontal padding
		tile       = 36 // typeTile's side
		gap        = 10 // listRowStyle's gap between the tile and the name
	)
	for _, name := range []string{"短.txt", "一个名字明显更长的截图文件.txt"} {
		row, ok := h.tester.AccessByRole(goui.RoleListItem, name)
		if !ok {
			t.Fatalf("找不到资源行 %q", name)
		}
		text, ok := h.tester.AccessByRole(goui.RoleText, name)
		if !ok {
			t.Fatalf("找不到资源名 %q", name)
		}
		if want := row.Bounds.X + rowPadding + tile + gap; text.Bounds.X != want {
			t.Errorf("资源名 %q 从 %v 开始，应为 %v（行左缘 %v + %d）",
				name, text.Bounds.X, want, row.Bounds.X, rowPadding+tile+gap)
		}
	}
}

// TestGridCardsKeepColumnWidth pins a card to the width of the column the
// grid fits. A card asking for the width of the row (s.Width(s.Fill) on the
// cell) made the cards that are there share the row among themselves, so a
// library of two resources showed two cards half a page wide instead of two
// cards the width of the columns, beside the places the missing ones would
// take.
func TestGridCardsKeepColumnWidth(t *testing.T) {
	sparse := firstRowCards(t, 2)
	full := firstRowCards(t, 8)
	if len(sparse) != 2 || len(full) <= len(sparse) {
		t.Fatalf("第一行卡片数：2 个资源 %v，8 个资源 %v", sparse, full)
	}
	for i, card := range sparse[:min(len(sparse), len(full))] {
		// The exact width follows the cards' content, so the test allows a
		// little: what it rules out is a card taking the room of the
		// columns that hold no item.
		if card.w > full[i].w*1.1 {
			t.Errorf("2 个资源时第 %d 张卡片宽 %v（x=%v），整行时 %v：卡片应保持列宽",
				i+1, card.w, card.x, full[i].w)
		}
	}
}

// gridCard is a cell of the grid as the window shows it.
type gridCard struct{ x, y, w float32 }

// firstRowCards returns the cards of the grid's first row, from the left,
// in a window of n resources.
func firstRowCards(t *testing.T, n int) []gridCard {
	t.Helper()
	h := newHarness(t)
	for i := range n {
		h.addNamedFile(t, fmt.Sprintf("卡片 %02d.txt", i))
	}
	h.app.Reload()
	waitIdle(t, h)
	h.app.ViewMode.Set(ViewModeGrid)
	h.tester.Frame()
	waitIdle(t, h)
	h.tester.Frame()

	if _, ok := h.tester.AccessByRole(goui.RoleList, "资源网格"); !ok {
		t.Fatalf("找不到资源网格")
	}
	var all []gridCard
	top := float32(math.MaxFloat32)
	for _, a := range h.tester.AccessAll() {
		if a.Role != goui.RoleListItem {
			continue
		}
		all = append(all, gridCard{x: a.Bounds.X, y: a.Bounds.Y, w: a.Bounds.W})
		top = min(top, a.Bounds.Y)
	}
	var row []gridCard
	for _, card := range all {
		if card.y == top {
			row = append(row, card)
		}
	}
	slices.SortFunc(row, func(a, b gridCard) int {
		switch {
		case a.x < b.x:
			return -1
		case a.x > b.x:
			return 1
		default:
			return 0
		}
	})
	return row
}
