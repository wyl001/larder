package main

import "testing"

// TestGlobalShortcutsDoNotCollide keeps the quick-capture and quick-search
// keys distinct from each other and from the main window's own search key, so
// registering one feature cannot take the keyboard of another.
func TestGlobalShortcutsDoNotCollide(t *testing.T) {
	if quickShortcut == searchShortcut {
		t.Fatalf("快速收藏与快速搜索使用同一快捷键：%q", quickShortcut)
	}
	for _, taken := range []string{"CmdOrCtrl+F", "Cmd+F", "Ctrl+F"} {
		if searchShortcut == taken {
			t.Fatalf("快速搜索占用了主窗口搜索键：%q", searchShortcut)
		}
	}
	if searchShortcut == "" || quickShortcut == "" {
		t.Fatal("快捷键不能为空")
	}
}
