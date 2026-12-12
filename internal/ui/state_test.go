package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wyl001/larder/internal/domain"
)

func TestPreferencesDefaultsAndCorruptionFallBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ui-state.json")
	if got := loadPreferences(path); got != defaultPreferences() {
		t.Fatalf("缺失文件时得到 %+v", got)
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadPreferences(path); got != defaultPreferences() {
		t.Fatalf("损坏文件时得到 %+v", got)
	}
	if err := os.WriteFile(path, []byte(`{"viewMode":"unknown","inspectorOpen":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got := loadPreferences(path)
	if got.ViewMode != ViewModeList || got.InspectorOpen {
		t.Fatalf("未知值没有回退：%+v", got)
	}
}

func TestPreferencesRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ui-state.json")
	want := workspacePreferences{ViewMode: ViewModeGrid, InspectorOpen: false}
	if err := savePreferences(path, want); err != nil {
		t.Fatal(err)
	}
	if got := loadPreferences(path); got != want {
		t.Fatalf("读回 %+v，预期 %+v", got, want)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("偏好文件权限为 %o", info.Mode().Perm())
	}
}

func TestViewModeAndInspectorPreferencesPersist(t *testing.T) {
	h := newHarness(t)
	h.app.PrefsPath = filepath.Join(t.TempDir(), "ui-state.json")
	h.addNamedFile(t, "偏好.txt")
	h.app.Reload()
	waitIdle(t, h)
	h.clickFrame(t, "网格视图")
	if h.app.ViewMode.Peek() != ViewModeGrid {
		t.Fatalf("视图没有切到网格：%v", h.app.ViewMode.Peek())
	}
	// A grid card does not choose on a single click in this test path; choose
	// the record through the service-backed list so the inspector exists.
	page, err := h.app.Library.Search(t.Context(), domain.Query{})
	if err != nil || len(page.Resources) == 0 {
		t.Fatalf("准备记录失败：%v", err)
	}
	h.app.selectResource(page.Resources[0].ID)
	waitIdle(t, h)
	h.clickFrame(t, "折叠")
	if h.app.InspectorOpen.Peek() {
		t.Fatal("检查器没有折叠")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if got := loadPreferences(h.app.PrefsPath); got.ViewMode == ViewModeGrid && !got.InspectorOpen {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("偏好没有写入：%+v", loadPreferences(h.app.PrefsPath))
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, ok := h.tester.Find("显示详情"); !ok {
		t.Errorf("折叠后没有重新打开的入口：%q", h.tester.Texts())
	}
	h.clickFrame(t, "显示详情")
	if !h.app.InspectorOpen.Peek() {
		t.Fatal("检查器没有重新打开")
	}
}
