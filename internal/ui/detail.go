package ui

import (
	"strings"

	"github.com/wyl001/larder/internal/domain"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	inspectorStyle     = s.Of(s.Width(320), s.Height(s.Fill), s.Background(palette.Inspector), s.BorderColor(palette.Hairline), s.BorderWidth(0, 0, 0, 1))
	inspectorHeadStyle = s.Of(s.Padding(14, 16), s.Gap(8), s.Align(s.Center))
	detailTitleStyle   = s.Of(s.FontSize(20), s.FontWeight(s.Semibold))
	detailCardStyle    = s.Of(
		s.Padding(10), s.Radius(10), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(palette.Hairline), s.Gap(6),
	)
	detailPathStyle    = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
	detailNoteStyle    = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	warningBoxStyle    = s.Of(s.Padding(10), s.Radius(9), s.Background(palette.WarningSoft), s.Gap(6))
	emptyDetailStyle   = s.Of(s.FontSize(11), s.TextColor(palette.TextFaint))
	detailHeadingStyle = s.Of(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.Padding(10, 0, 2, 0))
	infoLabelStyle     = s.Of(s.Width(68), s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
	infoValueStyle     = s.Of(s.FontSize(11), s.NoWrap(true))
	chipRowStyle       = s.Of(s.Gap(4), s.Wrap(true))
)

// inspector draws the context panel for the selected resource. It exists only
// while a selection is shown and the user has not collapsed it, so the content
// area never loses width to an empty placeholder.
func (a *App) inspector() {
	ui.Show(a.bound(func() bool { return a.Detail != nil && a.InspectorOpen.Get() }), func() {
		ui.Column().Style(inspectorStyle).Children(func() {
			ui.Dynamic(func() {
				// Detail, DetailCollections and DetailTags are plain model
				// fields: they change with a publish of Rev. Reading it here
				// makes the panel follow another chosen record or an edit,
				// since the Show around it stays true while both are non-nil.
				a.Rev.Get()
				detail := a.Detail
				if detail == nil {
					return
				}
				a.inspectorBody(detail)
			})
		})
	})
}

func (a *App) inspectorBody(detail *domain.Resource) {
	ui.Row().Style(inspectorHeadStyle).Children(func() {
		typeTile(detail.Type, 30)
		ui.Text(detail.Type.String()).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.Grow(1))
		if detail.DeletedAt == nil {
			edit := iconButton("pencil", "编辑")
			edit.OnClick(func() { a.editResource(*detail) })
		}
		collapse := iconButton("panel-right", "折叠")
		collapse.OnClick(func() { a.toggleInspector() })
	})
	ui.ScrollView().Style(s.Grow(1), s.Padding(0, 16, 16, 16)).Children(func() {
		if detail.DeletedAt != nil {
			ui.Column().Style(warningBoxStyle).Children(func() {
				ui.Row().Style(s.Gap(6)).Children(func() {
					ui.Icon(icon("trash-2")).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.Warning))
					ui.Text("这条收藏在回收站中，原始文件未被改动。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1))
				})
				ui.Row().Style(s.Gap(6)).Children(func() {
					ui.Button("恢复").OnClick(func() { a.restoreResource(detail.ID) })
					ui.Button("永久删除…").OnClick(func() { a.confirmPurge(detail.ID, detail.Name) })
				})
			})
		}
		ui.Text(detail.Name).Style(detailTitleStyle)
		ui.Text(detail.Type.String()).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		location := detail.Path
		if location == "" {
			location = detail.URI
		}
		// A website whose page icon was fetched when the inspector first
		// showed it: a dynamic binding follows that record's icon revision,
		// so a late-arriving icon draws in its tile without rebuilding the
		// panel. The fetch never blocks the panel.
		if detail.Type == domain.TypeURL {
			ui.Dynamic(func() {
				sig := a.iconSignal(detail.ID)
				sig.Get()
				if icon := a.ensureIcon(detail); icon != nil {
					ui.Image(icon).Fit(ui.Contain).Style(s.Height(44), s.Width(s.Fill))
				}
			})
		}
		ui.Column().Style(detailCardStyle).Children(func() {
			loc := ui.Text(location).Style(detailPathStyle)
			loc.Tooltip(location)
			ui.Row().Style(s.Gap(6)).Children(func() {
				openButton := primaryAction("打开", "external-link")
				openButton.OnClick(func() { a.openChosen() })
				if !detail.Type.Link() {
					reveal := secondaryAction("定位", "map-pin")
					reveal.OnClick(func() { a.reveal() })
				}
				more := iconButton("ellipsis", "更多资源操作")
				more.PopoverMenuButton(func(m *ui.Menu) {
					m.Item("刷新").Disabled(a.Busy.Peek()).OnClick(func() {
						a.refreshResource(detail.ID)
					})
					if !detail.Type.Link() {
						m.Item("重新定位").Disabled(a.Busy.Peek()).OnClick(func() {
							a.relocateResource(detail.ID, detail.Type == domain.TypeFolder)
						})
					}
					m.Separator()
					m.Item("删除").Disabled(a.Busy.Peek()).OnClick(func() {
						a.removeResource(detail.ID)
					})
				})
			})
		})

		if detail.Status == domain.StatusMissing || detail.Status == domain.StatusUnavailable {
			message := "路径不可访问，收藏记录仍然保留。"
			if detail.Status == domain.StatusMissing {
				message = "原始路径已不存在，收藏记录仍然保留。"
			}
			ui.Column().Style(warningBoxStyle).Children(func() {
				ui.Row().Style(s.Gap(6)).Children(func() {
					ui.Icon(icon("alert-triangle")).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.Warning))
					ui.Text(message).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1))
				})
				if !detail.Type.Link() {
					ui.Button("重新定位").OnClick(func() {
						a.relocate(detail.Type == domain.TypeFolder)
					})
				}
			})
		}

		a.detailHeading("分类")
		ui.Row().Style(chipRowStyle).Children(func() {
			ui.Show(func() bool { return len(a.DetailCollections) == 0 }, func() {
				ui.Text("不属于任何集合").Style(emptyDetailStyle)
			})
			ui.For(
				func() []domain.Collection { return a.DetailCollections },
				func(collection domain.Collection) string { return collection.ID },
				func(collection domain.Collection) { chip(collection.Name) },
			)
		})
		assign := ui.Button("分配集合…").Disabled(func() bool { return a.Busy.Get() })
		assign.OnClick(func() { a.AssigningCollections.Set(true) })

		a.detailHeading("标签")
		ui.Row().Style(chipRowStyle).Children(func() {
			ui.Show(func() bool { return len(a.DetailTags) == 0 }, func() {
				ui.Text("没有标签").Style(emptyDetailStyle)
			})
			ui.For(
				func() []domain.Tag { return a.DetailTags },
				func(tag domain.Tag) string { return tag.ID },
				func(tag domain.Tag) { chip("#" + tag.Name) },
			)
		})
		tags := ui.Button("分配标签…").Disabled(func() bool { return a.Busy.Get() })
		tags.OnClick(func() {
			a.TagDraft.Set(tagNameList(a.DetailTags))
			a.TagQuery.Set("")
			a.AssigningTags.Set(true)
		})

		a.detailHeading("备注")
		ui.Text(emptyPlaceholder(detail.Note, "没有备注")).Style(detailNoteStyle)
		note := ui.Button("编辑备注")
		note.OnClick(func() { a.editResource(*detail) })

		a.detailHeading("信息")
		a.detailInfoRow("收藏时间", formatTime(detail.CreatedAt))
		a.detailInfoRow("最近访问", formatOptional(detail.OpenedAt, "从未打开"))
		a.detailInfoRow("最近检查", formatOptional(detail.CheckedAt, "尚未检查"))
		a.detailInfoRow("状态", detail.Status.String())
	})
}

func (a *App) detailHeading(title string) {
	ui.Text(title).Style(detailHeadingStyle)
}

func (a *App) detailInfoRow(label, value string) {
	ui.Row().Style(s.Gap(8)).Children(func() {
		ui.Text(label).Style(infoLabelStyle)
		ui.Text(value).Style(infoValueStyle)
	})
}

func collectionNames(list []domain.Collection, empty string) string {
	if len(list) == 0 {
		return empty
	}
	names := make([]string, 0, len(list))
	for _, collection := range list {
		names = append(names, collection.Name)
	}
	return strings.Join(names, "、")
}

func tagNames(list []domain.Tag, empty string) string {
	if len(list) == 0 {
		return empty
	}
	names := make([]string, 0, len(list))
	for _, tag := range list {
		names = append(names, "#"+tag.Name)
	}
	return strings.Join(names, " ")
}

func emptyPlaceholder(value, empty string) string {
	if strings.TrimSpace(value) == "" {
		return empty
	}
	return value
}

// tagNameList is what the tag dialog starts from: the resource's tag names,
// each one whole even when the name contains spaces.
func tagNameList(tags []domain.Tag) []string {
	names := make([]string, 0, len(tags))
	for _, tag := range tags {
		names = append(names, tag.Name)
	}
	return names
}
