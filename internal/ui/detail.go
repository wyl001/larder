package ui

import (
	"strings"

	"github.com/wyl001/larder/internal/domain"

	"github.com/egoist/mygo/ui"
)

// inspector draws the context panel for the selected resource. It exists
// only while a selection is shown and the user has not collapsed it, so the
// content area never loses width to an empty placeholder.
func (a *App) inspector(c *ui.Context, t themeTokens) {
	detail := a.Detail
	if detail == nil {
		return
	}
	ui.Column(c).Width(320).FillHeight().Background(t.Inspector).
		BorderWidth(0, 0, 0, 1).BorderColor(t.Hairline).Children(func() {
		ui.Row(c).Padding(14, 16).Gap(8).AlignItems(ui.Center).Children(func() {
			typeTile(c, t, detail.Type, 30)
			ui.Text(c, detail.Type.String()).FontSize(11).FontWeight(600).TextColor(t.Theme.TextMuted).Grow(1)
			if b := iconButton(c, t, "pencil", "编辑"); b.Clicked() {
				a.editResource(*detail)
			}
			if b := iconButton(c, t, "panel-right", "折叠"); b.Clicked() {
				a.toggleInspector()
			}
		})
		ui.Scroll(c).Grow(1).Padding(0, 16, 16, 16).Children(func() {
			ui.Text(c, detail.Name).FontSize(20).FontWeight(600)
			ui.Text(c, detail.Type.String()).FontSize(11).TextColor(t.Theme.TextMuted)

			ui.Column(c).Padding(10).Radius(10).Background(t.Theme.Surface).Border(1, t.Hairline).Gap(6).Children(func() {
				location := detail.Path
				if location == "" {
					location = detail.URI
				}
				loc := ui.Text(c, location).FontSize(11).TextColor(t.Theme.TextMuted).SingleLine()
				loc.Tooltip(location)
				ui.Row(c).Gap(6).Children(func() {
					if b := primaryAction(c, "打开", "external-link"); b.Clicked() {
						a.open()
					}
					if !detail.Type.Link() {
						if b := secondaryAction(c, t, "定位", "map-pin"); b.Clicked() {
							a.reveal()
						}
					}
					more := iconButton(c, t, "ellipsis", "更多资源操作")
					more.PopoverMenuButton(func(m *ui.Menu) {
						if m.Item("刷新").Disabled(a.Busy).Chosen() {
							a.refreshResource(detail.ID)
						}
						if !detail.Type.Link() && m.Item("重新定位").Disabled(a.Busy).Chosen() {
							a.relocateResource(detail.ID, detail.Type == domain.TypeFolder)
						}
						m.Separator()
						if m.Item("删除").Disabled(a.Busy).Chosen() {
							a.removeResource(detail.ID)
						}
					})
				})
			})

			if detail.Status == domain.StatusMissing || detail.Status == domain.StatusUnavailable {
				message := "路径不可访问，收藏记录仍然保留。"
				if detail.Status == domain.StatusMissing {
					message = "原始路径已不存在，收藏记录仍然保留。"
				}
				ui.Column(c).Padding(10).Radius(9).Background(t.WarningSoft).Gap(6).Children(func() {
					ui.Row(c).Gap(6).Children(func() {
						ui.Icon(c, icon("alert-triangle")).Size(15, 15).TextColor(t.Theme.Warning)
						ui.Text(c, message).FontSize(11).TextColor(t.Theme.TextMuted).Grow(1)
					})
					if !detail.Type.Link() {
						if b := ui.Button(c, "重新定位").Clicked(); b {
							a.relocate(detail.Type == domain.TypeFolder)
						}
					}
				})
			}

			a.detailHeading(c, t, "分类")
			ui.Row(c).Gap(4).Wrap().Children(func() {
				if len(a.DetailCollections) == 0 {
					ui.Text(c, "不属于任何集合").FontSize(11).TextColor(t.TextFaint)
				}
				for _, collection := range a.DetailCollections {
					chip(c, t, collection.Name)
				}
			})
			if b := ui.Button(c, "分配集合…").Disabled(a.Busy).Clicked(); b {
				a.AssigningCollections = true
			}
			ui.Row(c).Gap(4).Wrap().Children(func() {
				if len(a.DetailTags) == 0 {
					ui.Text(c, "没有标签").FontSize(11).TextColor(t.TextFaint)
				}
				for _, tag := range a.DetailTags {
					chip(c, t, "#"+tag.Name)
				}
			})
			if b := ui.Button(c, "分配标签…").Disabled(a.Busy).Clicked(); b {
				a.TagDraft = joinTagNames(a.DetailTags)
				a.AssigningTags = true
			}

			a.detailHeading(c, t, "备注")
			ui.Text(c, emptyPlaceholder(detail.Note, "没有备注")).FontSize(12).TextColor(t.Theme.TextMuted)
			if b := ui.Button(c, "编辑备注").Clicked(); b {
				a.editResource(*detail)
			}

			a.detailHeading(c, t, "信息")
			a.detailInfoRow(c, t, "收藏时间", formatTime(detail.CreatedAt))
			a.detailInfoRow(c, t, "最近访问", formatOptional(detail.OpenedAt, "从未打开"))
			a.detailInfoRow(c, t, "最近检查", formatOptional(detail.CheckedAt, "尚未检查"))
			a.detailInfoRow(c, t, "状态", detail.Status.String())
		})
	})
}

func (a *App) detailHeading(c *ui.Context, t themeTokens, title string) {
	ui.Text(c, title).FontSize(11).FontWeight(600).TextColor(t.Theme.TextMuted).Padding(10, 0, 2, 0)
}

func (a *App) detailInfoRow(c *ui.Context, t themeTokens, label, value string) {
	ui.Row(c).Gap(8).Children(func() {
		ui.Text(c, label).Width(68).FontSize(11).TextColor(t.Theme.TextMuted).SingleLine()
		ui.Text(c, value).FontSize(11).SingleLine()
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

// joinTagNames renders the tags of a resource as the text the tag dialog
// edits: space-separated names, which is also how the detail shows them.
func joinTagNames(tags []domain.Tag) string {
	names := make([]string, 0, len(tags))
	for _, tag := range tags {
		names = append(names, tag.Name)
	}
	return strings.Join(names, " ")
}
