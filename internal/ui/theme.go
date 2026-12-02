package ui

import (
	"github.com/wyl001/larder/internal/domain"

	"github.com/egoist/mygo/ui"
)

// themeTokens carries the theme and the few product colors MyGo's Theme has
// no field for. They are computed once per frame from the system appearance,
// so both windows follow the desktop without a settings page.
type themeTokens struct {
	Theme       *ui.Theme
	Sidebar     ui.Color
	Inspector   ui.Color
	Chip        ui.Color
	Hairline    ui.Color
	TextFaint   ui.Color
	RowHover    ui.Color
	AccentSoft  ui.Color
	SuccessSoft ui.Color
	WarningSoft ui.Color
	DangerSoft  ui.Color
}

const brandAccent = "#4F5BD5"
const brandViolet = "#8B5CF6"

// applyProductTheme installs the Larder palette on the window and
// returns the extra tokens. The system's dark mode, high contrast and text
// scale still apply through WithPreferences; the brand accent stays fixed so
// both windows look like one product.
func applyProductTheme(c *ui.Context) themeTokens {
	tokens := paletteFor(c.Theme(), c.Theme().Dark, c.Preferences())
	c.SetTheme(tokens.Theme)
	return tokens
}

// paletteFor is the pure part of the theme: tests use it to check contrast
// without a window, and applyProductTheme uses it for both windows.
func paletteFor(base *ui.Theme, dark bool, prefs ...ui.Preferences) themeTokens {
	copied := *base
	copied.FontSize = 13
	copied.Spacing = 4
	copied.Radius = 10
	copied.ScrollbarWidth = 8

	t := copied.WithAccent(ui.Hex(brandAccent))
	if len(prefs) > 0 {
		t = t.WithPreferences(prefs[0]).WithAccent(ui.Hex(brandAccent))
	}
	// The accent is a deep blue in both appearances: selected rows and
	// primary buttons use it as a fill, so their text must be light. The
	// system accent may be a pale color, and WithAccent derives near-black
	// text for those; override the derived text to the brand's.
	t.AccentText = ui.Hex("#FFFFFF")
	if dark {
		t.Background = ui.Hex("#171A16")
		t.Surface = ui.Hex("#20241F")
		t.SurfaceHover = ui.Hex("#282D27")
		t.SurfacePressed = ui.Hex("#30362E")
		t.Border = ui.Hex("#373D33")
		t.Text = ui.Hex("#F2F3ED")
		t.TextMuted = ui.Hex("#A9B0A4")
		t.Danger = ui.Hex("#E07E76")
		t.Warning = ui.Hex("#D6A85C")
		t.Success = ui.Hex("#78C69C")
		t.Scrollbar = ui.RGBA(255, 255, 255, 0.26)
	} else {
		t.Background = ui.Hex("#F5F5F1")
		t.Surface = ui.Hex("#FFFFFF")
		t.SurfaceHover = ui.Hex("#F0F0EA")
		t.SurfacePressed = ui.Hex("#E6E6DE")
		t.Border = ui.Hex("#DCDCD3")
		t.Text = ui.Hex("#1C1E1A")
		t.TextMuted = ui.Hex("#6F736B")
		t.Danger = ui.Hex("#B5473F")
		t.Warning = ui.Hex("#A66A16")
		t.Success = ui.Hex("#2F7B58")
		t.Scrollbar = ui.RGBA(28, 30, 26, 0.22)
	}
	if len(prefs) > 0 && prefs[0].HighContrast {
		t.Focus.A = 255
	}

	tokens := themeTokens{
		Theme:       t,
		AccentSoft:  t.Accent.Alpha(0.13),
		SuccessSoft: t.Success.Alpha(0.12),
		WarningSoft: t.Warning.Alpha(0.13),
		DangerSoft:  t.Danger.Alpha(0.12),
	}
	if dark {
		tokens.Sidebar = ui.Hex("#111410")
		tokens.Inspector = ui.Hex("#1B1F1A")
		tokens.Chip = ui.Hex("#272C26")
		tokens.Hairline = ui.Hex("#2B3029")
		tokens.TextFaint = ui.Hex("#858C81")
		tokens.RowHover = ui.Hex("#252A24")
	} else {
		tokens.Sidebar = ui.Hex("#ECECE6")
		tokens.Inspector = ui.Hex("#FBFBF8")
		tokens.Chip = ui.Hex("#F0F0EA")
		tokens.Hairline = ui.Hex("#E5E5DD")
		tokens.TextFaint = ui.Hex("#9A9C95")
		tokens.RowHover = ui.Hex("#F0F0EA")
	}
	return tokens
}

// typeVisual returns the icon, foreground and soft background of a resource
// type. A type color is never the only signal: callers show the type name
// beside it.
func typeVisual(t themeTokens, typ domain.Type) (*ui.SVG, ui.Color, ui.Color) {
	dark := t.Theme.Dark
	var name string
	var fg ui.Color
	switch typ {
	case domain.TypeFile:
		name, fg = "file-text", ui.Hex("#5B6B8C")
		if dark {
			fg = ui.Hex("#AEBBDD")
		}
	case domain.TypeFolder:
		name, fg = "folder", ui.Hex("#A8792C")
		if dark {
			fg = ui.Hex("#D8B46B")
		}
	case domain.TypeURL:
		name, fg = "globe", ui.Hex("#3B7EA1")
		if dark {
			fg = ui.Hex("#8CC5E2")
		}
	case domain.TypeGitRepo:
		name, fg = "git-branch", ui.Hex("#7A5AA6")
		if dark {
			fg = ui.Hex("#C0A3E8")
		}
	case domain.TypeImage:
		name, fg = "image", ui.Hex("#A24B76")
		if dark {
			fg = ui.Hex("#E19CBE")
		}
	case domain.TypeVideo:
		name, fg = "film", ui.Hex("#2F7B73")
		if dark {
			fg = ui.Hex("#8FD1C8")
		}
	default:
		name, fg = "layers", t.Theme.TextMuted
	}
	return icon(name), fg, fg.Alpha(0.12)
}
