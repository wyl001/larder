package ui

import (
	"runtime"

	"github.com/wyl001/larder/internal/domain"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Shared styles, decoded once: the window reuses them for every row and row
// of a list, which is what keeps a page of a thousand rows as cheap to build
// as one of ten.
var (
	// iconButtonStyle is the quiet square a toolbar action sits in.
	iconButtonStyle = s.Of(
		s.Width(30), s.Height(30),
		s.Align(s.Center), s.Justify(s.Center),
		s.Radius(8),
		// Hover is a style of the state, so the button lights up as the
		// pointer goes over it without the view running again.
		s.Hover(s.Background(palette.Chip)),
	)
	primaryActionStyle   = s.Of(s.Padding(7, 13), s.Radius(8), s.Gap(6))
	secondaryActionStyle = s.Of(s.Padding(6, 11), s.Radius(8), s.Gap(6))
	chipStyle            = s.Of(s.Padding(3, 8), s.Radius(7), s.Background(palette.Chip))
	removableChipStyle   = s.Of(s.Padding(2, 6, 2, 3), s.Radius(7), s.Background(palette.Chip), s.Gap(4))
	statusChipStyle      = s.Of(s.Padding(2, 7), s.Radius(6))
	sectionLabelStyle    = s.Of(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
	mutedSmallStyle      = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	faintSmallStyle      = s.Of(s.FontSize(11), s.TextColor(palette.TextFaint))
	// navRowStyle is the shape every navigation row shares; the look of the
	// row is what changes with the choice and the pointer.
	navRowStyle      = s.Of(s.Height(30), s.Padding(0, 8), s.Radius(8), s.Gap(6))
	navChildRowStyle = s.Of(navRowStyle, s.PaddingStart(28))
	navSelectedStyle = s.Of(s.Background(palette.AccentSoft))
)

// brandMark draws the small product mark used in both windows. It echoes the
// existing app icon: an indigo-violet rounded tile with a white ring.
func brandMark() ui.Element {
	mark := ui.Box().Style(
		s.Width(28), s.Height(28), s.Radius(8),
		s.Align(s.Center), s.Justify(s.Center),
		ui.GradientFill(ui.LinearGradient{From: s.Hex(brandAccent), To: s.Hex(brandViolet), Angle: 135}),
	)
	mark.Children(func() {
		ui.Box().Style(s.Width(13), s.Height(13), s.Radius(7), s.BorderWidth(2.5), s.BorderColor(s.RGBA(255, 255, 255, 230)))
	})
	return mark
}

// iconButton is a quiet toolbar button. Its label names it for assistive
// technology and tests; the icon is decoration.
func iconButton(name, label string) ui.Element {
	b := ui.ButtonBase().Label(label).Style(iconButtonStyle)
	b.Children(func() {
		ui.Icon(icon(name)).Style(s.Width(17), s.Height(17))
	})
	return b
}

// smallIconButton is iconButton at the size a navigation section header uses.
func smallIconButton(name, label string) ui.Element {
	b := ui.ButtonBase().Label(label).Style(s.Of(iconButtonStyle, s.Width(22), s.Height(22), s.Hover(s.Background(palette.Chip))))
	b.Children(func() {
		ui.Icon(icon(name)).Style(s.Width(14), s.Height(14))
	})
	return b
}

// primaryAction is the one high-emphasis action in a view or dialog.
func primaryAction(label, iconName string) ui.Element {
	b := ui.PrimaryButton("").Label(label).Style(primaryActionStyle)
	b.Children(func() {
		if iconName != "" {
			ui.Icon(icon(iconName)).Style(s.Width(16), s.Height(16))
		}
		ui.Text(label).Style(s.FontWeight(s.Semibold), s.NoWrap(true))
	})
	return b
}

// secondaryAction is an outlined action beside a primary one.
func secondaryAction(label, iconName string) ui.Element {
	b := ui.Button("").Label(label).Style(secondaryActionStyle)
	b.Children(func() {
		if iconName != "" {
			ui.Icon(icon(iconName)).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted))
		}
		ui.Text(label).Style(s.FontSize(12), s.NoWrap(true))
	})
	return b
}

// typeTile is the icon block used by list rows and quick-capture choices.
func typeTile(typ domain.Type, size float32) ui.Element {
	svg, fg, bg := typeVisual(typ)
	box := ui.Box().Style(s.Width(size), s.Height(size), s.Radius(size*0.27), s.Align(s.Center), s.Justify(s.Center), s.Background(bg))
	box.Children(func() {
		ui.Icon(svg).Style(s.Width(size*0.48), s.Height(size*0.48), s.TextColor(fg))
	})
	return box
}

// dynamicAttr is a style that a signal changes: s.Dynamic gives attributes
// from Go that runs again, which is what an attribute built by a function of
// the state needs.
func dynamicAttr(fn func() s.Attr) s.Attr {
	return s.Dynamic(fn)
}

// chip is a static label, as for a tag or a filter.
func chip(text string) ui.Element {
	row := ui.Row().Style(chipStyle)
	row.Children(func() {
		ui.Text(text).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
	})
	return row
}

// removableChip is a filter condition with its own removal target.
func removableChip[V ui.StringValue](text V, label string, remove func()) ui.Element {
	row := ui.Row().Style(removableChipStyle)
	row.Children(func() {
		ui.Text(text).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
		x := ui.ButtonBase().Label(label).Style(s.Of(
			s.Width(16), s.Height(16), s.Align(s.Center), s.Justify(s.Center), s.Radius(4),
			s.Hover(s.Background(s.Palette.SurfaceHover)),
		))
		x.Children(func() { ui.Icon(icon("x")).Style(s.Width(10), s.Height(10), s.TextColor(s.Palette.TextMuted)) })
		x.OnClick(remove)
	})
	return row
}

// statusChip shows only a condition worth attention, so ordinary unchecked
// rows stay quiet.
func statusChip(status domain.Status) ui.Element {
	label, fg, bg := "", s.Palette.TextMuted, palette.Chip
	switch status {
	case domain.StatusMissing:
		label, fg, bg = "路径缺失", s.Palette.Danger, palette.DangerSoft
	case domain.StatusUnavailable:
		label, fg, bg = "暂不可访问", s.Palette.Warning, palette.WarningSoft
	case domain.StatusActive:
		label, fg, bg = "可用", s.Palette.Success, palette.SuccessSoft
	}
	if label == "" {
		return ui.Element{}
	}
	row := ui.Row().Style(statusChipStyle, s.Background(bg))
	row.Children(func() {
		ui.Text(label).Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(fg), s.NoWrap(true))
	})
	return row
}

// sectionLabel is the quiet caption above a group of controls.
func sectionLabel(text string) ui.Element {
	return ui.Text(text).Style(sectionLabelStyle)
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
