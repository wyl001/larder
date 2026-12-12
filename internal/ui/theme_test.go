package ui

import (
	"testing"

	s "github.com/egoist/mygo/style"
)

// TestProductThemeContrast checks the palette itself, without a window. The
// widget colors are the ones a selected row or a dialog actually uses.
func TestProductThemeContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		theme := productTheme(dark)
		if theme.Background == theme.Text {
			t.Errorf("dark=%v: 背景和正文同色", dark)
		}
		if theme.Surface == theme.Background {
			t.Errorf("dark=%v: 表面和背景没有区分", dark)
		}
		if theme.Accent == theme.Text {
			t.Errorf("dark=%v: 强调色与正文同色", dark)
		}
		if palette.Sidebar == theme.Background {
			t.Errorf("dark=%v: 侧栏和内容区没有色阶差", dark)
		}
		if theme.FontSize < 12 {
			t.Errorf("dark=%v: 字号 %v 太小", dark, theme.FontSize)
		}
	}
}

// TestProductThemeIsOpaque guards the one trap the 1.0 color type has: a
// color built as a struct literal is unset and paints nothing, so every
// product color has to come from s.Hex, s.RGB, s.RGBA, s.LightDark or a
// theme field.
func TestProductThemeIsOpaque(t *testing.T) {
	for _, dark := range []bool{false, true} {
		theme := productTheme(dark)
		for name, c := range map[string]s.Color{
			"background": theme.Background,
			"surface":    theme.Surface,
			"text":       theme.Text,
			"accent":     theme.Accent,
			"border":     theme.Border,
		} {
			if !c.IsSet() {
				t.Errorf("dark=%v: %s 颜色未设置", dark, name)
			}
		}
		if !palette.Sidebar.IsSet() || !palette.Hairline.IsSet() || !palette.Chip.IsSet() {
			t.Errorf("dark=%v: 产品色未设置", dark)
		}
	}
}
