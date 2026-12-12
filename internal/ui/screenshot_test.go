package ui

import (
	"image/png"
	"os"
	"testing"

	"github.com/wyl001/larder/internal/perf"
)

// TestRenderScreenshots writes the four states a reviewer compares. It runs
// only with LARDER_SCREENSHOTS set, so normal test runs stay fast and do
// not write files.
//
// LARDER_SCREENSHOTS_DEMO=1 fills the library with the mixed sample data
// (files, folders, pages, repositories, collections and tags) instead of two
// placeholder rows, so the frames in the README show a library in use.
func TestRenderScreenshots(t *testing.T) {
	if os.Getenv("LARDER_SCREENSHOTS") == "" {
		t.Skip("set LARDER_SCREENSHOTS=1 to write frames")
	}
	dir := os.Getenv("LARDER_SCREENSHOT_DIR")
	if dir == "" {
		dir = t.TempDir()
	}
	h := newHarness(t)
	if os.Getenv("LARDER_SCREENSHOTS_DEMO") == "1" {
		// The sample dataset names its tags 标签 01…10; the frames in the
		// README read better with tags a person would actually use.
		dataset, err := perf.Seed(t.Context(), h.db, 24)
		if err != nil {
			t.Fatal(err)
		}
		names := []string{"待读", "重要", "设计", "开发", "灵感", "归档", "复盘", "参考", "稍后", "学习"}
		for i, tag := range dataset.Tags {
			if i == len(names) {
				break
			}
			if err := h.app.Library.RenameTag(t.Context(), tag.ID, names[i]); err != nil {
				t.Fatal(err)
			}
		}
	} else {
		h.addNamedFile(t, "截图甲.txt")
		h.addNamedFile(t, "截图乙.txt")
	}
	h.app.Reload()
	waitIdle(t, h)
	if page, err := h.app.Library.Search(t.Context(), DefaultQuery()); err == nil && len(page.Resources) > 0 {
		h.app.selectResource(page.Resources[0].ID)
	}
	waitIdle(t, h)

	for _, dark := range []bool{false, true} {
		h.tester.SetDark(dark)
		for _, mode := range []ViewMode{ViewModeList, ViewModeGrid} {
			h.app.ViewMode.Set(mode)
			h.tester.Frame()
			img := h.tester.Image()
			name := "list"
			if mode == ViewModeGrid {
				name = "grid"
			}
			if dark {
				name += "-dark"
			} else {
				name += "-light"
			}
			file, err := os.Create(dir + "/" + name + ".png")
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(file, img); err != nil {
				file.Close()
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
}
