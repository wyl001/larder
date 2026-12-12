package ui

import (
	"strings"
	"testing"

	goui "github.com/egoist/mygo/ui"
)

// chooseMenu opens a menu button drawn in the window and chooses one item,
// then waits for the command it ran to settle. A drawn menu is a popover, so
// the item is a click on its own label rather than a system menu's choice.
func (h *harness) chooseMenu(t *testing.T, trigger string, path ...string) {
	t.Helper()
	if err := h.tester.Click(trigger); err != nil {
		t.Fatalf("打开菜单 %q：%v", trigger, err)
	}
	h.tester.Frame()
	for _, label := range path {
		if err := h.tester.Click(label); err != nil {
			t.Fatalf("菜单 %q 选择 %v：%v（文本：%q）", trigger, path, err, h.tester.Texts())
		}
		h.tester.Frame()
	}
	waitIdle(t, h)
}

// openMenu opens a drawn menu and returns the texts the window shows, leaving
// it open.
func (h *harness) openMenu(t *testing.T, trigger string) []string {
	t.Helper()
	if err := h.tester.Click(trigger); err != nil {
		t.Fatalf("打开菜单 %q：%v", trigger, err)
	}
	h.tester.Frame()
	return h.tester.Texts()
}

func (h *harness) closeMenu(t *testing.T) {
	t.Helper()
	h.tester.CloseMenu()
	h.tester.Frame()
}

// chooseFilter opens the filter popover, chooses one option of one select,
// and closes the popover again.
func findAccess(t uiTester, role goui.AccessRole, name string) (goui.AccessInfo, bool) {
	for _, info := range t.AccessAll() {
		if info.Role == role && info.Name == name {
			return info, true
		}
	}
	return goui.AccessInfo{}, false
}

type uiTester interface {
	AccessAll() []goui.AccessInfo
}

func (h *harness) chooseFilter(t *testing.T, trigger, option string) {
	t.Helper()
	if !h.app.FilterOpen.Peek() {
		if err := h.tester.Click("筛选"); err != nil {
			t.Fatalf("打开筛选：%v", err)
		}
		h.tester.Frame()
	}
	popup, ok := findAccess(h.tester, goui.RolePopUpButton, trigger)
	if !ok {
		t.Fatalf("找不到筛选器 %q：%v", trigger, h.tester.AccessAll())
	}
	h.tester.ClickAt(goui.Point{X: popup.Bounds.X + popup.Bounds.W/2, Y: popup.Bounds.Y + popup.Bounds.H/2})
	h.tester.Frame()
	dimension := strings.TrimSuffix(trigger, "筛选")
	item, ok := findAccess(h.tester, goui.RoleListItem, dimension+"："+option)
	if !ok {
		t.Fatalf("筛选器 %q 没有选项 %q：%v", trigger, option, h.tester.AccessAll())
	}
	h.tester.ClickAt(goui.Point{X: item.Bounds.X + item.Bounds.W/2, Y: item.Bounds.Y + item.Bounds.H/2})
	waitIdle(t, h)
	if h.app.FilterOpen.Peek() {
		h.clickFrame(t, "完成")
	}
}
