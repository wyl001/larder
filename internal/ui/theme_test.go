package ui

import (
	"testing"

	goui "github.com/egoist/mygo/ui"
)

// TestProductThemeContrast checks the palette itself, without a window. The
// widget colors are the ones a selected row or a dialog actually uses.
func TestProductThemeContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		tokens := themeForTest(dark)
		if tokens.Theme.Background == tokens.Theme.Text {
			t.Errorf("dark=%v: 背景和正文同色", dark)
		}
		if tokens.Theme.Surface == tokens.Theme.Background {
			t.Errorf("dark=%v: 表面和背景没有区分", dark)
		}
		if tokens.Theme.Accent == tokens.Theme.Text {
			t.Errorf("dark=%v: 强调色与正文同色", dark)
		}
		if tokens.Sidebar == tokens.Theme.Background {
			t.Errorf("dark=%v: 侧栏和内容区没有色阶差", dark)
		}
		if tokens.Theme.FontSize < 12 {
			t.Errorf("dark=%v: 字号 %v 太小", dark, tokens.Theme.FontSize)
		}
	}
}

// themeForTest builds the palette without a widget context: the same values
// applyProductTheme installs.
func themeForTest(dark bool) themeTokens {
	base := goui.LightTheme()
	if dark {
		base = goui.DarkTheme()
	}
	return paletteFor(base, dark)
}
