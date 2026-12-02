package ui

import (
	"runtime"

	"github.com/wyl001/larder/internal/domain"

	"github.com/egoist/mygo/ui"
)

// brandMark draws the small product mark used in both windows. It echoes the
// existing app icon: an indigo-violet rounded tile with a white ring.
func brandMark(c *ui.Context, t themeTokens) ui.Element {
	mark := ui.Box(c).Size(28, 28).Radius(8).Center().Gradient(ui.Hex(brandAccent), ui.Hex(brandViolet), 135)
	mark.Children(func() {
		ui.Box(c).Size(13, 13).Radius(7).Border(2.5, ui.RGBA(255, 255, 255, 230))
	})
	return mark
}

// iconButton is a quiet toolbar button. Its label names it for assistive
// technology and tests; the icon is decoration.
func iconButton(c *ui.Context, t themeTokens, name, label string) ui.Element {
	b := ui.ButtonBase(c).Label(label).Size(30, 30).Center().Radius(8)
	if b.Hovered() {
		b.Background(t.Chip)
	}
	b.Children(func() {
		ui.Icon(c, icon(name)).Size(17, 17)
	})
	return b
}

// primaryAction is the one high-emphasis action in a view or dialog.
func primaryAction(c *ui.Context, label, iconName string) ui.Element {
	b := ui.PrimaryButton(c, "").Label(label).Padding(7, 13).Radius(8).Gap(6)
	b.Children(func() {
		if iconName != "" {
			ui.Icon(c, icon(iconName)).Size(16, 16)
		}
		ui.Text(c, label).FontWeight(600).SingleLine()
	})
	return b
}

// secondaryAction is an outlined action beside a primary one.
func secondaryAction(c *ui.Context, t themeTokens, label, iconName string) ui.Element {
	b := ui.Button(c, "").Label(label).Padding(6, 11).Radius(8).Gap(6)
	b.Children(func() {
		if iconName != "" {
			ui.Icon(c, icon(iconName)).Size(15, 15).TextColor(t.Theme.TextMuted)
		}
		ui.Text(c, label).FontSize(12).SingleLine()
	})
	return b
}

// typeTile is the icon block used by list rows and quick-capture choices.
func typeTile(c *ui.Context, t themeTokens, typ domain.Type, size float32) ui.Element {
	svg, fg, bg := typeVisual(t, typ)
	box := ui.Box(c).Size(size, size).Radius(size * 0.27).Center().Background(bg)
	box.Children(func() {
		ui.Icon(c, svg).Size(size*0.48, size*0.48).TextColor(fg)
	})
	return box
}

// chip is a static label, as for a tag or a filter.
func chip(c *ui.Context, t themeTokens, text string) ui.Element {
	return ui.Row(c).Padding(3, 8).Radius(7).Background(t.Chip).Children(func() {
		ui.Text(c, text).FontSize(11).TextColor(t.Theme.TextMuted).SingleLine()
	})
}

// removableChip is a filter condition with its own removal target.
func removableChip(c *ui.Context, t themeTokens, text, label string, remove func()) ui.Element {
	row := ui.Row(c).Padding(2, 6, 2, 3).Radius(7).Background(t.Chip).Gap(4)
	row.Children(func() {
		ui.Text(c, text).FontSize(11).TextColor(t.Theme.TextMuted).SingleLine()
		x := ui.ButtonBase(c).Label(label).Size(16, 16).Center().Radius(4)
		if x.Hovered() {
			x.Background(t.Theme.SurfaceHover)
		}
		x.Children(func() { ui.Icon(c, icon("x")).Size(10, 10).TextColor(t.Theme.TextMuted) })
		if x.Clicked() {
			remove()
		}
	})
	return row
}

// statusChip shows only a condition worth attention, so ordinary unchecked
// rows stay quiet.
func statusChip(c *ui.Context, t themeTokens, status domain.Status) ui.Element {
	label, fg, bg := "", t.Theme.TextMuted, t.Chip
	switch status {
	case domain.StatusMissing:
		label, fg, bg = "路径缺失", t.Theme.Danger, t.DangerSoft
	case domain.StatusUnavailable:
		label, fg, bg = "暂不可访问", t.Theme.Warning, t.WarningSoft
	case domain.StatusActive:
		label, fg, bg = "可用", t.Theme.Success, t.SuccessSoft
	}
	if label == "" {
		return ui.Element{}
	}
	return ui.Row(c).Padding(2, 7).Radius(6).Background(bg).Children(func() {
		ui.Text(c, label).FontSize(10).FontWeight(600).TextColor(fg).SingleLine()
	})
}

// sectionLabel is the quiet caption above a group of controls.
func sectionLabel(c *ui.Context, t themeTokens, text string) ui.Element {
	return ui.Text(c, text).FontSize(11).FontWeight(600).TextColor(t.Theme.TextMuted)
}

// shortcutHint names the quick-capture accelerator in the platform's idiom.
func shortcutHint() string {
	if runtime.GOOS == "darwin" {
		return "⌘⇧Space"
	}
	return "Ctrl+Shift+Space"
}

// searchHint names the search accelerator in the platform's idiom.
func searchHint() string {
	if runtime.GOOS == "darwin" {
		return "⌘F"
	}
	return "Ctrl+F"
}
