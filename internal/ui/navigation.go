package ui

import (
	"fmt"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"

	"github.com/egoist/mygo/ui"
)

// sidebar draws the index: the product identity, the scopes that narrow the
// library, and the quick-capture entry. Low-frequency management lives in
// section menus so the pane stays readable.
func (a *App) sidebar(c *ui.Context, t themeTokens) {
	ui.Column(c).Width(236).FillHeight().Background(t.Sidebar).Children(func() {
		ui.Row(c).Height(64).Padding(16, 16).Gap(10).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(t.Hairline).Children(func() {
			brandMark(c, t)
			ui.Column(c).Grow(1).Gap(1).Children(func() {
				ui.Text(c, "Larder").FontSize(14).FontWeight(600).SingleLine()
				ui.Text(c, "本地资料库").FontSize(11).TextColor(t.Theme.TextMuted).SingleLine()
			})
		})
		ui.Scroll(c).Grow(1).Padding(8, 8).Children(func() {
			a.navTree(c, t)
			// Leave room below the last row, as a document's paragraph space.
			ui.Box(c).Height(12)
		})
		a.sidebarFooter(c, t)
	})
}

func (a *App) navTree(c *ui.Context, t themeTokens) {
	active := a.activeKey()
	tree := ui.TreeBase(c)
	tree.Root.Gap(1).Children(func() {
		// Everything.
		c.Key("nav:all")
		item := tree.Item(nil)
		row := item.Row.Height(32).Padding(0, 8).Radius(8).Gap(8)
		selected := active == ""
		if selected {
			row.Background(t.AccentSoft)
			row.AccessSelected(true)
		} else if row.Hovered() {
			row.Background(t.RowHover)
		}
		row.Children(func() {
			icon := ui.Icon(c, icon("layers")).Size(16, 16)
			if selected {
				icon.TextColor(t.Theme.Accent)
			} else {
				icon.TextColor(t.Theme.TextMuted)
			}
			label := ui.Text(c, "全部资源").Grow(1).FontSize(12).SingleLine()
			if selected {
				label.FontWeight(600).TextColor(t.Theme.Accent)
			}
			a.navCount(c, t, a.Counts.Total, selected, true)
		})
		if row.Clicked() {
			a.chooseNothing()
		}

		if active == filterResultKey {
			c.Key("nav:filter-result")
			item := tree.Item(nil)
			row := item.Row.Height(32).Padding(0, 8).PaddingStart(24).Radius(8).Gap(8).Background(t.AccentSoft)
			row.AccessSelected(true)
			row.Children(func() {
				ui.Icon(c, icon("sliders-horizontal")).Size(15, 15).TextColor(t.Theme.Accent)
				ui.Text(c, "筛选结果").Grow(1).FontSize(12).FontWeight(600).TextColor(t.Theme.Accent)
			})
		}

		// Types.
		openTypes := a.Open[groupTypes]
		c.Key("nav:section:types")
		typeSection := tree.Item(&openTypes)
		typeRow := typeSection.Row.Height(30).Padding(0, 8).Radius(8).Gap(6)
		if typeRow.Hovered() {
			typeRow.Background(t.RowHover)
		}
		typeRow.Children(func() {
			arrow := ui.Icon(c, icon("chevron-down")).Size(14, 14).TextColor(t.Theme.TextMuted)
			if !openTypes {
				arrow.Rotate(-90)
			}
			if arrow.Clicked() {
				openTypes = !openTypes
			}
			label := ui.Text(c, "类型").Grow(1).FontSize(11).FontWeight(600).TextColor(t.Theme.TextMuted)
			label.OnClick(func() { openTypes = !openTypes })
		})
		typeSection.Group(func() {
			for _, typ := range []domain.Type{
				domain.TypeFile, domain.TypeFolder, domain.TypeURL,
				domain.TypeGitRepo, domain.TypeImage, domain.TypeVideo,
			} {
				c.Key("nav:type:" + string(typ))
				typeItem := tree.Item(nil)
				typeRow := typeItem.Row.Height(30).Padding(0, 8).PaddingStart(28).Radius(8).Gap(8)
				selected := active == "type:"+string(typ)
				if selected {
					typeRow.Background(t.AccentSoft)
					typeRow.AccessSelected(true)
				} else if typeRow.Hovered() {
					typeRow.Background(t.RowHover)
				}
				typeRow.Children(func() {
					svg, fg, _ := typeVisual(t, typ)
					icon := ui.Icon(c, svg).Size(15, 15).TextColor(fg)
					_ = icon
					label := ui.Text(c, typ.String()).Grow(1).FontSize(12).SingleLine()
					if selected {
						label.FontWeight(600).TextColor(t.Theme.Accent)
					}
					a.navCount(c, t, a.Counts.ByType[typ], selected, false)
				})
				if typeRow.Clicked() {
					a.chooseType(typ)
				}
			}
		})
		a.Open[groupTypes] = openTypes

		// Collections.
		openCollections := a.Open[groupCollections]
		c.Key("nav:section:collections")
		collectionSection := tree.Item(&openCollections)
		collectionRow := collectionSection.Row.Height(30).Padding(0, 8).Radius(8).Gap(6)
		if collectionRow.Hovered() {
			collectionRow.Background(t.RowHover)
		}
		collectionRow.Children(func() {
			arrow := ui.Icon(c, icon("chevron-down")).Size(14, 14).TextColor(t.Theme.TextMuted)
			if !openCollections {
				arrow.Rotate(-90)
			}
			if arrow.Clicked() {
				openCollections = !openCollections
			}
			label := ui.Text(c, "集合").Grow(1).FontSize(11).FontWeight(600).TextColor(t.Theme.TextMuted)
			label.OnClick(func() { openCollections = !openCollections })
			plus := iconButton(c, t, "plus", "新建集合").Size(22, 22)
			if plus.Clicked() {
				a.openNewCollection("")
			}
			more := iconButton(c, t, "ellipsis", "集合操作").Size(22, 22)
			more.PopoverMenuButton(a.collectionSectionMenu)
		})
		collectionSection.Group(func() {
			if len(a.Collections) == 0 {
				ui.Text(c, "还没有集合").TextColor(t.TextFaint).FontSize(11).Padding(4, 28)
			}
			for _, node := range a.Collections {
				a.navCollection(c, t, tree, node, active)
			}
		})
		a.Open[groupCollections] = openCollections

		// Tags.
		openTags := a.Open[groupTags]
		c.Key("nav:section:tags")
		tagSection := tree.Item(&openTags)
		tagRow := tagSection.Row.Height(30).Padding(0, 8).Radius(8).Gap(6)
		if tagRow.Hovered() {
			tagRow.Background(t.RowHover)
		}
		tagRow.Children(func() {
			arrow := ui.Icon(c, icon("chevron-down")).Size(14, 14).TextColor(t.Theme.TextMuted)
			if !openTags {
				arrow.Rotate(-90)
			}
			if arrow.Clicked() {
				openTags = !openTags
			}
			label := ui.Text(c, "标签").Grow(1).FontSize(11).FontWeight(600).TextColor(t.Theme.TextMuted)
			label.OnClick(func() { openTags = !openTags })
			plus := iconButton(c, t, "plus", "新建标签").Size(22, 22)
			if plus.Clicked() {
				a.TagName = ""
				a.RenamingTag, a.TagTarget = true, ""
			}
			more := iconButton(c, t, "ellipsis", "标签操作").Size(22, 22)
			more.PopoverMenuButton(a.tagSectionMenu)
		})
		tagSection.Group(func() {
			if len(a.Tags) == 0 {
				ui.Text(c, "还没有标签").TextColor(t.TextFaint).FontSize(11).Padding(4, 28)
			}
			for _, tag := range a.Tags {
				c.Key("nav:tag:" + tag.ID)
				tagItem := tree.Item(nil)
				tagRow := tagItem.Row.Height(30).Padding(0, 8).PaddingStart(28).Radius(8).Gap(8)
				selected := active == "tag:"+tag.ID
				if selected {
					tagRow.Background(t.AccentSoft)
					tagRow.AccessSelected(true)
				} else if tagRow.Hovered() {
					tagRow.Background(t.RowHover)
				}
				tagRow.Children(func() {
					ui.Icon(c, icon("tag")).Size(14, 14).TextColor(t.Theme.TextMuted)
					label := ui.Text(c, "#"+tag.Name).Grow(1).FontSize(12).SingleLine()
					if selected {
						label.FontWeight(600).TextColor(t.Theme.Accent)
					}
					a.navCount(c, t, a.Counts.ByTag[tag.ID], selected, false)
				})
				if tagRow.Clicked() {
					a.chooseTag(tag)
				}
			}
		})
		a.Open[groupTags] = openTags
	})
}

func (a *App) navCollection(c *ui.Context, t themeTokens, tree ui.TreeParts, node *service.CollectionNode, active string) {
	collection := node.Collection
	c.Key("nav:collection:" + collection.ID)
	open := a.Open[collection.ID]
	var item ui.TreeItemParts
	if len(node.Children) > 0 {
		item = tree.Item(&open)
	} else {
		item = tree.Item(nil)
	}
	row := item.Row.Height(30).Padding(0, 8).PaddingStart(12 + float32(item.Depth())*12).Radius(8).Gap(6)
	selected := active == "collection:"+collection.ID
	if selected {
		row.Background(t.AccentSoft)
		row.AccessSelected(true)
	} else if row.Hovered() {
		row.Background(t.RowHover)
	}
	row.Children(func() {
		if len(node.Children) > 0 {
			arrow := ui.Icon(c, icon("chevron-down")).Size(13, 13).TextColor(t.Theme.TextMuted)
			if !open {
				arrow.Rotate(-90)
			}
			if arrow.Clicked() {
				open = !open
			}
		} else {
			ui.Box(c).Size(13, 13)
		}
		ui.Icon(c, icon("library")).Size(14, 14).TextColor(t.Theme.TextMuted)
		label := ui.Text(c, collection.Name).Grow(1).FontSize(12).SingleLine()
		if selected {
			label.FontWeight(600).TextColor(t.Theme.Accent)
		}
		a.navCount(c, t, a.Counts.ByCollection[collection.ID], selected, false)
	})
	if row.Clicked() {
		a.chooseCollection(collection)
	}
	row.ContextMenu(func(m *ui.Menu) {
		a.collectionMenu(m, collection.ID)
	})
	if len(node.Children) > 0 {
		item.Group(func() {
			for _, child := range node.Children {
				a.navCollection(c, t, tree, child, active)
			}
		})
	}
	a.Open[collection.ID] = open
}

func (a *App) navCount(c *ui.Context, t themeTokens, n int, selected bool, showZero bool) {
	if n == 0 && !showZero {
		return
	}
	text := ui.Text(c, fmt.Sprint(n)).FontSize(10).SingleLine()
	if selected {
		text.TextColor(t.Theme.Accent)
	} else {
		text.TextColor(t.TextFaint)
	}
}

func (a *App) sidebarFooter(c *ui.Context, t themeTokens) {
	ui.Column(c).Padding(10, 12).Gap(8).BorderWidth(1, 0, 0, 0).BorderColor(t.Hairline).Children(func() {
		if a.ShortcutError != nil {
			ui.Row(c).Gap(6).Children(func() {
				ui.Icon(c, icon("alert-triangle")).Size(14, 14).TextColor(t.Theme.Warning)
				ui.Text(c, "全局快捷键已被占用，请用「快速收藏」按钮").FontSize(10).TextColor(t.Theme.TextMuted)
			})
		}
		if a.TrayError != nil {
			ui.Row(c).Gap(6).Children(func() {
				ui.Icon(c, icon("alert-triangle")).Size(14, 14).TextColor(t.Theme.Warning)
				ui.Text(c, "托盘图标不可用，可用快捷键或再次启动恢复窗口").FontSize(10).TextColor(t.Theme.TextMuted)
			})
		}
		quick := ui.Button(c, "").Label("快速收藏").FillWidth().Padding(7, 9).Radius(9).Gap(8)
		quick.Children(func() {
			ui.Icon(c, icon("zap")).Size(15, 15).TextColor(t.Theme.Accent)
			ui.Text(c, "快速收藏").Grow(1).FontSize(12).FontWeight(600).SingleLine()
			ui.Text(c, shortcutHint()).FontSize(10).TextColor(t.TextFaint)
		})
		if quick.Clicked() && a.OpenQuick != nil && a.Quick != nil && !a.Busy {
			a.OpenQuick()
		}
	})
}

// openNewCollection is shared by the sidebar's plain + button and menus.
func (a *App) openNewCollection(parent string) {
	a.CollectionName, a.CollectionParent = "", parent
	a.RenamingCollection, a.CollectionTarget = false, ""
	a.EditingCollection = true
}

func (a *App) collectionSectionMenu(m *ui.Menu) {
	if m.Item("新建集合").Chosen() {
		a.openNewCollection("")
	}
	id := a.Query.CollectionID
	if id == "" {
		return
	}
	m.Separator()
	if m.Item("新建子集合").Chosen() {
		a.openNewCollection(id)
	}
	if m.Item("重命名集合").Chosen() {
		a.OpenRenameCollection(domain.Collection{ID: id, Name: a.collectionName(id)})
	}
	if m.Item("移动集合").Chosen() {
		a.MoveTarget, a.MoveParent, a.MoveMessage = id, "", ""
		a.MovingCollection = true
	}
	if m.Item("删除集合").Chosen() {
		a.deleteCollection(id)
	}
}

func (a *App) collectionMenu(m *ui.Menu, id string) {
	if m.Item("新建子集合").Chosen() {
		a.openNewCollection(id)
	}
	if m.Item("重命名集合").Chosen() {
		a.OpenRenameCollection(domain.Collection{ID: id, Name: a.collectionName(id)})
	}
	if m.Item("移动集合").Chosen() {
		a.MoveTarget, a.MoveParent, a.MoveMessage = id, "", ""
		a.MovingCollection = true
	}
	if m.Item("删除集合").Chosen() {
		a.deleteCollection(id)
	}
}

func (a *App) tagSectionMenu(m *ui.Menu) {
	if m.Item("新建标签").Chosen() {
		a.TagName = ""
		a.RenamingTag, a.TagTarget = true, ""
	}
	id := a.Query.TagID
	if id == "" {
		return
	}
	m.Separator()
	if m.Item("重命名标签").Chosen() {
		a.renameTag(domain.Tag{ID: id, Name: a.tagName(id)})
	}
	if m.Item("删除标签").Chosen() {
		a.deleteTag(id)
	}
}
