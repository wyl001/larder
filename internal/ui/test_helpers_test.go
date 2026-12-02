package ui

import (
	"strings"
	"testing"

	goui "github.com/egoist/mygo/ui"
)

// chooseMenu opens a drawn menu button and chooses one item, then waits for
// the command it ran to settle.
func (h *harness) chooseMenu(t *testing.T, trigger string, path ...string) {
	t.Helper()
	if err := h.tester.Click(trigger); err != nil {
		t.Fatalf("打开菜单 %q：%v", trigger, err)
	}
	h.tester.Frame()
	if err := h.tester.ChooseMenuItem(path...); err != nil {
		t.Fatalf("菜单 %q 选择 %v：%v（菜单：%v）", trigger, path, err, h.tester.Menu())
	}
	waitIdle(t, h)
}

// openMenu opens a menu and returns its labels, leaving it open.
func (h *harness) openMenu(t *testing.T, trigger string) []string {
	t.Helper()
	if err := h.tester.Click(trigger); err != nil {
		t.Fatalf("打开菜单 %q：%v", trigger, err)
	}
	h.tester.Frame()
	labels := h.tester.Menu()
	if len(labels) == 0 {
		t.Fatalf("菜单 %q 没有打开", trigger)
	}
	return labels
}

func (h *harness) closeMenu(t *testing.T) {
	t.Helper()
	h.tester.CloseMenu()
	h.tester.Frame()
}

// chooseFilter opens the filter popover, chooses one option of one select,
// and closes the popover again.
func findAccess(t uiTester, role goui.Role, name string) (goui.AccessInfo, bool) {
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
	if !h.app.FilterOpen {
		if err := h.tester.Click("筛选"); err != nil {
			t.Fatalf("打开筛选：%v", err)
		}
		h.tester.Frame()
	}
	popup, ok := findAccess(h.tester, goui.RolePopUpButton, trigger)
	if !ok {
		t.Fatalf("找不到筛选器 %q：%v", trigger, h.tester.AccessAll())
	}
	h.tester.ClickAt(popup.Bounds.X+popup.Bounds.W/2, popup.Bounds.Y+popup.Bounds.H/2)
	h.tester.Frame()
	dimension := strings.TrimSuffix(trigger, "筛选")
	item, ok := findAccess(h.tester, goui.RoleOption, dimension+"："+option)
	if !ok {
		t.Fatalf("筛选器 %q 没有选项 %q：%v", trigger, option, h.tester.AccessAll())
	}
	h.tester.ClickAt(item.Bounds.X+item.Bounds.W/2, item.Bounds.Y+item.Bounds.H/2)
	waitIdle(t, h)
	if h.app.FilterOpen {
		h.clickFrame(t, "完成")
	}
}
