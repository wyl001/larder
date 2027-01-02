package ui

import (
	"github.com/wyl001/larder/internal/domain"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const brandAccent = "#4F5BD5"
const brandViolet = "#8B5CF6"

// palette holds the few product colors MyGo's theme has no field for: the
// panes' own surfaces, the hairlines between them, and the soft tints behind
// chips and status labels. They are adaptive pairs, so both windows follow the
// desktop's appearance without a settings page, and they resolve against the
// window's theme as they paint rather than when the view is made.
var palette = struct {
	Sidebar     s.Color
	Inspector   s.Color
	Chip        s.Color
	Hairline    s.Color
	TextFaint   s.Color
	RowHover    s.Color
	AccentSoft  s.Color
	SuccessSoft s.Color
	WarningSoft s.Color
	DangerSoft  s.Color
}{
	Sidebar:     s.LightDark(s.Hex("#ECECE6"), s.Hex("#111410")),
	Inspector:   s.LightDark(s.Hex("#FBFBF8"), s.Hex("#1B1F1A")),
	Chip:        s.LightDark(s.Hex("#F0F0EA"), s.Hex("#272C26")),
	Hairline:    s.LightDark(s.Hex("#E5E5DD"), s.Hex("#2B3029")),
	TextFaint:   s.LightDark(s.Hex("#9A9C95"), s.Hex("#858C81")),
	RowHover:    s.LightDark(s.Hex("#F0F0EA"), s.Hex("#252A24")),
	AccentSoft:  s.Hex(brandAccent).Alpha(0.13),
	SuccessSoft: s.LightDark(s.Hex("#2F7B58"), s.Hex("#78C69C")).Alpha(0.12),
	WarningSoft: s.LightDark(s.Hex("#A66A16"), s.Hex("#D6A85C")).Alpha(0.13),
	DangerSoft:  s.LightDark(s.Hex("#B5473F"), s.Hex("#E07E76")).Alpha(0.12),
}

// productTheme is the Larder look for one appearance: MyGo's theme with the
// product's type scale, corners and colors. The brand accent stays fixed so
// both windows look like one product, and white text sits on it, because
// selected rows and primary buttons use it as a fill.
func productTheme(dark bool, prefs ...ui.Preferences) *ui.Theme {
	base := ui.LightTheme()
	if dark {
		base = ui.DarkTheme()
	}
	t := *base
	t.FontSize = 13
	t.Spacing = 4
	t.Radius = 10
	t.ScrollbarWidth = 8
	t = *t.WithAccent(s.Hex(brandAccent))
	t.AccentText = s.Hex("#FFFFFF")
	if dark {
		t.Background = s.Hex("#171A16")
		t.Surface = s.Hex("#20241F")
		t.SurfaceHover = s.Hex("#282D27")
		t.SurfacePressed = s.Hex("#30362E")
		t.Border = s.Hex("#373D33")
		t.Text = s.Hex("#F2F3ED")
		t.TextMuted = s.Hex("#A9B0A4")
		t.Danger = s.Hex("#E07E76")
		t.Warning = s.Hex("#D6A85C")
		t.Success = s.Hex("#78C69C")
		t.Scrollbar = s.RGBA(255, 255, 255, 0.26)
	} else {
		t.Background = s.Hex("#F5F5F1")
		t.Surface = s.Hex("#FFFFFF")
		t.SurfaceHover = s.Hex("#F0F0EA")
		t.SurfacePressed = s.Hex("#E6E6DE")
		t.Border = s.Hex("#DCDCD3")
		t.Text = s.Hex("#1C1E1A")
		t.TextMuted = s.Hex("#6F736B")
		t.Danger = s.Hex("#B5473F")
		t.Warning = s.Hex("#A66A16")
		t.Success = s.Hex("#2F7B58")
		t.Scrollbar = s.RGBA(28, 30, 26, 0.22)
	}
	if len(prefs) > 0 {
		// The window's own theme does not follow the desktop's settings by
		// itself, so the text scale, the high contrast border and the
		// accent's contrast are applied here.
		t = *t.WithPreferences(prefs[0])
		t.AccentText = s.Hex("#FFFFFF")
		if prefs[0].HighContrast {
			t.Focus.A = 255
		}
	}
	return &t
}

// installProductTheme puts both appearances on the window and keeps them in
// step with the desktop's accessibility settings. It is one effect, so the
// theme is installed before the first element is made and again when the
// preferences change.
func installProductTheme() {
	c := ui.Current()
	ui.Effect(func() {
		prefs := c.Preferences()
		c.SetThemes(productTheme(false, prefs), productTheme(true, prefs))
	})
}

// typeVisual returns the icon, foreground and soft background of a resource
// type. A type color is never the only signal: callers show the type name
// beside it.
func typeVisual(typ domain.Type) (*ui.SVG, s.Color, s.Color) {
	var name string
	var fg s.Color
	switch typ {
	case domain.TypeFile:
		name, fg = "file-text", s.LightDark(s.Hex("#5B6B8C"), s.Hex("#AEBBDD"))
	case domain.TypeFolder:
		name, fg = "folder", s.LightDark(s.Hex("#A8792C"), s.Hex("#D8B46B"))
	case domain.TypeURL:
		name, fg = "globe", s.LightDark(s.Hex("#3B7EA1"), s.Hex("#8CC5E2"))
	case domain.TypeGitRepo:
		name, fg = "git-branch", s.LightDark(s.Hex("#7A5AA6"), s.Hex("#C0A3E8"))
	case domain.TypeImage:
		name, fg = "image", s.LightDark(s.Hex("#A24B76"), s.Hex("#E19CBE"))
	case domain.TypeVideo:
		name, fg = "film", s.LightDark(s.Hex("#2F7B73"), s.Hex("#8FD1C8"))
	default:
		name, fg = "layers", s.Palette.TextMuted
	}
	return icon(name), fg, fg.Alpha(0.12)
}
