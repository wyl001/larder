package ui

import (
	"fmt"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The navigation's shared styles. Every row of every section is one of these
// bundles, so a navigation of a thousand collections mounts cheaply.
var (
	sidebarStyle       = s.Of(s.Width(236), s.Height(s.Fill), s.Background(palette.Sidebar))
	sidebarHeaderStyle = s.Of(
		s.Height(64), s.Padding(16, 16), s.Gap(10), s.Align(s.Center),
		s.BorderColor(palette.Hairline), s.BorderWidth(0, 0, 1, 0),
	)
	sidebarFooterStyle = s.Of(
		s.Padding(10, 12), s.Gap(8),
		s.BorderColor(palette.Hairline), s.BorderWidth(1, 0, 0, 0),
	)
	sidebarScrollStyle = s.Of(s.Grow(1), s.Padding(8, 8))
	navRowHover        = s.Hover(s.Background(palette.RowHover))
	navSectionRowStyle = s.Of(s.Height(30), s.Padding(0, 8), s.Radius(8), s.Gap(6), navRowHover)
	navItemRowStyle    = s.Of(s.Height(32), s.Padding(0, 8), s.Radius(8), s.Gap(8), navRowHover)
	navLeafRowStyle    = s.Of(navSectionRowStyle, navRowHover)
	navLabelStyle      = s.Of(s.Grow(1), s.FontSize(12), s.NoWrap(true))
	navSectionLabel    = s.Of(s.Grow(1), s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
	navArrowStyle      = s.Of(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
	emptyNavStyle      = s.Of(s.TextColor(palette.TextFaint), s.FontSize(11), s.Padding(4, 28))
	warningRowStyle    = s.Of(s.Gap(6))
	warningTextStyle   = s.Of(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
)

// sidebar draws the index: the product identity, the scopes that narrow the
// library, and the quick-capture entry. Low-frequency management lives in
// section menus so the pane stays readable.
func (a *App) sidebar() {
	ui.Column().Style(sidebarStyle).Children(func() {
		ui.Row().Style(sidebarHeaderStyle).Children(func() {
			brandMark()
			ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
				ui.Text("Larder").Style(s.FontSize(14), s.FontWeight(s.Semibold), s.NoWrap(true))
				ui.Text("本地资料库").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
			})
		})
		ui.ScrollView().Style(sidebarScrollStyle).Children(func() {
			a.navTree()
			// Leave room below the last row, as a document's paragraph space.
			ui.Box().Style(s.Height(12))
		})
		a.sidebarFooter()
	})
}

func (a *App) navTree() {
	ui.Column().Style(s.Gap(1)).Children(func() {
		a.navAllRow()
		a.navScopeRows()
		ui.Show(a.bound(func() bool { return a.activeKey() == filterResultKey }), func() {
			a.navFilterResultRow()
		})
		a.navSection("类型", groupTypes, a.typeSection)
		a.navSection("集合", groupCollections, a.collectionSection)
		a.navSection("标签", groupTags, a.tagSection)
	})
}

// navScopeRows are the common views: recent visits, recent saves, missing
// files and the recycle bin. They are presets like the type rows: choosing one
// narrows the same query, so the keyword and the filter popover keep working
// on top of it.
func (a *App) navScopeRows() {
	for _, row := range []struct {
		scope domain.Scope
		label string
		icon  string
		count func() int
	}{
		{domain.ScopeRecentOpened, "最近访问", "zap", func() int { return a.Counts.RecentOpened }},
		{domain.ScopeRecentAdded, "最近收藏", "plus", func() int { return a.Counts.RecentAdded }},
		{domain.ScopeMissing, "失效文件", "alert-triangle", func() int { return a.Counts.Missing }},
		{domain.ScopeTrash, "回收站", "trash-2", func() int { return a.Counts.Trash }},
	} {
		row := row
		selected := a.bound(func() bool { return a.activeKey() == "scope:"+string(row.scope) })
		ui.Row().Style(dynamicAttr(func() s.Attr {
			return s.Of(navItemRowStyle, s.PaddingStart(24), s.When(selected, s.Background(palette.AccentSoft)))
		})).Children(func() {
			ui.Icon(icon(row.icon)).Style(s.Width(15), s.Height(15), s.TextColor(func() s.Color {
				if selected() {
					return s.Palette.Accent
				}
				return s.Palette.TextMuted
			}))
			ui.Text(row.label).Style(navLabelStyle, navSelectedText(selected), navSelectedWeight(selected))
			a.navCount(a.bound(row.count), selected, false)
		}).OnClick(func() { a.chooseScope(row.scope) })
	}
}

// navSection draws one collapsible group: its header, and its rows while the
// section is open. The header's arrow turns as the section closes, and the
// section's own rows are made only while it shows.
func (a *App) navSection(title, key string, rows func()) {
	open := a.openSignal(key)
	ui.Row().Style(navSectionRowStyle).Children(func() {
		ui.Icon(icon("chevron-down")).Style(navArrowStyle, s.Rotate(func() float32 {
			if open.Get() {
				return 0
			}
			return -90
		}))
		label := ui.Text(title).Style(navSectionLabel)
		label.OnClick(func() { open.Set(!open.Peek()) })
		switch key {
		case groupCollections:
			plus := smallIconButton("plus", "新建集合")
			plus.OnClick(func() { a.openNewCollection("") })
			more := smallIconButton("ellipsis", "集合操作")
			more.PopoverMenuButton(a.collectionSectionMenu)
		case groupTags:
			plus := smallIconButton("plus", "新建标签")
			plus.OnClick(func() {
				a.TagName.Set("")
				a.openNewTag()
			})
			more := smallIconButton("ellipsis", "标签操作")
			more.PopoverMenuButton(a.tagSectionMenu)
		}
	})
	ui.Show(open, rows)
}

// navAllRow is the whole-library scope, always first.
func (a *App) navAllRow() {
	selected := a.bound(func() bool { return a.activeKey() == "" })
	ui.Row().Style(dynamicAttr(func() s.Attr {
		return s.Of(navItemRowStyle, s.When(selected, s.Background(palette.AccentSoft)))
	})).Children(func() {
		ui.Icon(icon("layers")).Style(
			s.Width(16), s.Height(16),
			s.TextColor(func() s.Color {
				if selected() {
					return s.Palette.Accent
				}
				return s.Palette.TextMuted
			}),
		)
		ui.Text("全部资源").Style(navLabelStyle, navSelectedText(selected))
		a.navCount(a.bound(func() int { return a.Counts.Total }), selected, true)
	}).OnClick(func() { a.chooseNothing() })
}

// navFilterResultRow names a combination of filters, when one is set.
func (a *App) navFilterResultRow() {
	ui.Row().Style(s.Of(navItemRowStyle, s.PaddingStart(24), s.Background(palette.AccentSoft))).Children(func() {
		ui.Icon(icon("sliders-horizontal")).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.Accent))
		ui.Text("筛选结果").Style(navLabelStyle, s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
	})
}

// navSelectedText is the look of a chosen row's label.
func navSelectedText(selected func() bool) s.Attr {
	return s.TextColor(func() s.Color {
		if selected() {
			return s.Palette.Accent
		}
		return s.Palette.Text
	})
}

// navSelectedWeight is the weight of a chosen row's label.
func navSelectedWeight(selected func() bool) s.Attr {
	return s.FontWeight(func() s.Weight {
		if selected() {
			return s.Semibold
		}
		return s.Regular
	})
}

func (a *App) typeSection() {
	ui.Dynamic(func() {
		for _, typ := range []domain.Type{
			domain.TypeFile, domain.TypeFolder, domain.TypeURL,
			domain.TypeGitRepo, domain.TypeImage, domain.TypeVideo,
		} {
			typ := typ
			selected := a.bound(func() bool { return a.activeKey() == "type:"+string(typ) })
			ui.Row().Style(dynamicAttr(func() s.Attr {
				return s.Of(navItemRowStyle, s.PaddingStart(28), s.When(selected, s.Background(palette.AccentSoft)))
			})).Children(func() {
				svg, fg, _ := typeVisual(typ)
				ui.Icon(svg).Style(s.Width(15), s.Height(15), s.TextColor(fg))
				ui.Text(typ.String()).Style(navLabelStyle, navSelectedText(selected), navSelectedWeight(selected))
				a.navCount(a.bound(func() int { return a.Counts.ByType[typ] }), selected, false)
			}).OnClick(func() { a.chooseType(typ) })
		}
	})
}

func (a *App) collectionSection() {
	ui.Show(a.bound(func() bool { return len(a.Collections) == 0 }), func() {
		ui.Text("还没有集合").Style(emptyNavStyle)
	})
	ui.For(
		tracked(a, func() []*service.CollectionNode { return a.Collections }),
		func(node *service.CollectionNode) string { return node.Collection.ID },
		func(node *service.CollectionNode) { a.navCollection(node) },
	)
}

func (a *App) tagSection() {
	ui.Show(a.bound(func() bool { return len(a.Tags) == 0 }), func() {
		ui.Text("还没有标签").Style(emptyNavStyle)
	})
	ui.For(
		tracked(a, func() []domain.Tag { return a.Tags }),
		func(tag domain.Tag) string { return tag.ID },
		func(tag domain.Tag) { a.navTag(tag) },
	)
}

// navCollection draws one collection and, while it is open, its children.
func (a *App) navCollection(node *service.CollectionNode) {
	collection := node.Collection
	selected := a.bound(func() bool { return a.activeKey() == "collection:"+collection.ID })
	hasChildren := len(node.Children) > 0
	open := a.openSignal(collection.ID)
	ui.Column().Children(func() {
		ui.Row().Style(dynamicAttr(func() s.Attr {
			style := s.Of(navLeafRowStyle, s.PaddingStart(12), s.When(selected, s.Background(palette.AccentSoft)))
			return style
		})).Children(func() {
			if hasChildren {
				arrow := ui.Icon(icon("chevron-down")).Style(navArrowStyle, s.Rotate(func() float32 {
					if open.Get() {
						return 0
					}
					return -90
				}))
				arrow.OnClick(func() { open.Set(!open.Peek()) })
			} else {
				ui.Box().Style(s.Width(13), s.Height(13))
			}
			ui.Icon(icon("library")).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
			ui.Text(collection.Name).Style(navLabelStyle, navSelectedText(selected), navSelectedWeight(selected))
			a.navCount(a.bound(func() int { return a.Counts.ByCollection[collection.ID] }), selected, false)
		}).OnClick(func() {
			a.chooseCollection(collection)
		}).ContextMenu(func(m *ui.Menu) {
			a.collectionMenu(m, collection.ID)
		})
		if hasChildren {
			ui.Show(open, func() {
				ui.Column().Children(func() {
					ui.For(
						tracked(a, func() []*service.CollectionNode { return node.Children }),
						func(child *service.CollectionNode) string { return child.Collection.ID },
						func(child *service.CollectionNode) { a.navCollection(child) },
					)
				})
			})
		}
	})
}

func (a *App) navTag(tag domain.Tag) {
	selected := a.bound(func() bool { return a.activeKey() == "tag:"+tag.ID })
	ui.Row().Style(dynamicAttr(func() s.Attr {
		return s.Of(navChildRowStyle, s.When(selected, s.Background(palette.AccentSoft)))
	})).Children(func() {
		ui.Icon(icon("tag")).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
		ui.Text("#"+tag.Name).Style(navLabelStyle, navSelectedText(selected), navSelectedWeight(selected))
		a.navCount(a.bound(func() int { return a.Counts.ByTag[tag.ID] }), selected, false)
	}).OnClick(func() {
		a.chooseTag(tag)
	})
}

// navCount is the small total beside a row. A zero shows only where the
// section always shows its count, so a quiet tag stays quiet.
func (a *App) navCount(n func() int, selected func() bool, showZero bool) {
	if showZero {
		ui.Text(func() string { return fmt.Sprint(n()) }).Style(
			s.FontSize(10), s.NoWrap(true),
			s.TextColor(func() s.Color {
				if selected() {
					return s.Palette.Accent
				}
				return palette.TextFaint
			}),
		)
		return
	}
	ui.Show(func() bool { return n() > 0 }, func() {
		ui.Text(func() string { return fmt.Sprint(n()) }).Style(
			s.FontSize(10), s.NoWrap(true),
			s.TextColor(func() s.Color {
				if selected() {
					return s.Palette.Accent
				}
				return palette.TextFaint
			}),
		)
	})
}

func (a *App) sidebarFooter() {
	ui.Column().Style(sidebarFooterStyle).Children(func() {
		ui.Show(func() bool { return a.ShortcutError.Get() != nil }, func() {
			a.warningRow("全局快捷键已被占用，请用「快速收藏」按钮")
		})
		ui.Show(func() bool { return a.SearchShortcutError.Get() != nil }, func() {
			a.warningRow("搜索快捷键已被占用，请用「快速搜索」按钮")
		})
		ui.Show(func() bool { return a.TrayError.Get() != nil }, func() {
			a.warningRow("托盘图标不可用，可用快捷键或再次启动恢复窗口")
		})
		search := ui.Button("").Label("快速搜索").Style(s.Width(s.Fill), s.Padding(7, 9), s.Radius(9), s.Gap(8))
		search.Children(func() {
			ui.Icon(icon("search")).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted))
			ui.Text("快速搜索").Style(s.Grow(1), s.FontSize(12), s.FontWeight(s.Semibold), s.NoWrap(true))
			ui.Text(searchShortcutHint()).Style(s.FontSize(10), s.TextColor(palette.TextFaint))
		})
		search.OnClick(func() {
			if a.OpenSearch != nil && a.QuickSearch != nil {
				a.OpenSearch()
			}
		})
		quick := ui.Button("").Label("快速收藏").Style(s.Width(s.Fill), s.Padding(7, 9), s.Radius(9), s.Gap(8))
		quick.Children(func() {
			ui.Icon(icon("zap")).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.Accent))
			ui.Text("快速收藏").Style(s.Grow(1), s.FontSize(12), s.FontWeight(s.Semibold), s.NoWrap(true))
			ui.Text(shortcutHint()).Style(s.FontSize(10), s.TextColor(palette.TextFaint))
		})
		quick.OnClick(func() {
			if a.OpenQuick != nil && a.Quick != nil && !a.Busy.Peek() {
				a.OpenQuick()
			}
		})
	})
}

func (a *App) warningRow(text string) {
	ui.Row().Style(warningRowStyle).Children(func() {
		ui.Icon(icon("alert-triangle")).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Warning))
		ui.Text(text).Style(warningTextStyle)
	})
}

// openNewCollection is shared by the sidebar's plain + button and menus.
func (a *App) openNewCollection(parent string) {
	a.CollectionName.Set("")
	a.CollectionParent = parent
	a.RenamingCollection, a.CollectionTarget = false, ""
	a.EditingCollection.Set(true)
}

func (a *App) collectionSectionMenu(m *ui.Menu) {
	m.Item("新建集合").OnClick(func() {
		a.openNewCollection("")
	})
	id := a.Query.CollectionID
	if id == "" {
		return
	}
	m.Separator()
	m.Item("新建子集合").OnClick(func() {
		a.openNewCollection(id)
	})
	m.Item("重命名集合").OnClick(func() {
		a.OpenRenameCollection(domain.Collection{ID: id, Name: a.collectionName(id)})
	})
	m.Item("移动集合").OnClick(func() {
		a.startMoveCollection(id)
	})
	m.Item("删除集合").OnClick(func() {
		a.deleteCollection(id)
	})
}

func (a *App) collectionMenu(m *ui.Menu, id string) {
	m.Item("新建子集合").OnClick(func() {
		a.openNewCollection(id)
	})
	m.Item("重命名集合").OnClick(func() {
		a.OpenRenameCollection(domain.Collection{ID: id, Name: a.collectionName(id)})
	})
	m.Item("移动集合").OnClick(func() {
		a.startMoveCollection(id)
	})
	m.Item("删除集合").OnClick(func() {
		a.deleteCollection(id)
	})
}

func (a *App) tagSectionMenu(m *ui.Menu) {
	m.Item("新建标签").OnClick(func() {
		a.TagName.Set("")
		a.openNewTag()
	})
	id := a.Query.TagID
	if id == "" {
		return
	}
	m.Separator()
	m.Item("重命名标签").OnClick(func() {
		a.renameTag(domain.Tag{ID: id, Name: a.tagName(id)})
	})
	m.Item("删除标签").OnClick(func() {
		a.deleteTag(id)
	})
}
