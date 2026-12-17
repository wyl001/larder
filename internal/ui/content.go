package ui

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/wyl001/larder/internal/domain"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Shared styles of the work area, decoded once: a page of a thousand rows
// costs what one of ten costs. searchFieldStyle keeps the insets SearchField
// reserves for its magnifier and clear button.
var (
	contentStyle     = s.Of(s.Grow(1), s.Height(s.Fill), s.Background(s.Palette.Background))
	headerStyle      = s.Of(s.Height(72), s.Padding(20, 24), s.Gap(16), s.Align(s.Center))
	titleStyle       = s.Of(s.FontSize(23), s.FontWeight(s.Semibold), s.NoWrap(true))
	subtitleStyle    = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
	searchBarStyle   = s.Of(s.Padding(4, 24), s.Gap(8))
	searchFieldStyle = s.Of(
		s.Padding(7, 28), s.Radius(9), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.Grow(1), s.MaxWidth(560),
	)
	viewToggleStyle      = s.Of(s.Padding(2), s.Radius(9), s.Background(palette.Chip), s.Gap(1))
	viewToggleButtonBase = s.Of(s.Width(28), s.Height(28), s.Align(s.Center), s.Justify(s.Center), s.Radius(7),
		s.Hover(s.Background(palette.RowHover)))
	// A list row is a box as wide as the list, and it stacks what the row
	// function makes: horizontal is what puts the row's parts side by side
	// from the left edge. Align(Center) centres them down the row, and the
	// row function's own ui.Row() grows across it.
	listRowStyle = s.Of(s.Direction(s.Horizontal), s.Height(54), s.Padding(0, 10), s.Gap(10), s.Align(s.Center))
	listStyle    = s.Of(s.Grow(1), s.Padding(12, 24), s.Gap(2))
	gridStyle    = s.Of(s.Grow(1), s.Padding(12, 24))
	// A grid cell is already as wide as its column and as high as the row
	// (the grid sizes it), so the card must not ask for the width of the
	// row: Width(Fill) here made every cell claim the whole row, and the
	// cells shared it among themselves instead of the columns the grid
	// fitted. The card inside fills the cell on its own.
	gridCardStyle = s.Of(
		s.Padding(8), s.Radius(12),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(palette.Hairline),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	)
	emptyStateStyle  = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Padding(0, 0, 40, 0))
	skeletonRowStyle = s.Of(s.Height(56), s.Padding(8), s.Radius(10), s.Background(palette.Chip), s.Gap(10))
	skeletonBoxStyle = s.Of(s.Background(s.Palette.Surface))
	statusBarStyle   = s.Of(s.Padding(0, 24, 6, 24), s.Gap(8))
)

// content draws the work area: title, the one search entry, filters, and the
// list or grid. It is the visual center of the window.
func (a *App) content() {
	ui.Column().Style(contentStyle).Children(func() {
		a.contentHeader()
		a.searchBar()
		// The chips of the active filters come and go with the condition,
		// which is what Show is for: a plain if would decide once.
		ui.Show(a.bound(a.hasFilters), func() {
			a.activeFilters()
		})
		ui.Show(a.bound(a.hasSelection), func() {
			a.selectionBar()
		})
		a.feedback()
		ui.Box().Style(s.Grow(1)).Children(func() {
			a.contentBody()
		})
		ui.Show(a.bound(a.hasMore), func() {
			ui.Row().Style(s.Justify(s.Center), s.Padding(0, 0, 12, 0)).Children(func() {
				ui.Button("加载更多").Disabled(func() bool { return a.Searching.Get() || a.Busy.Get() }).OnClick(func() {
					a.loadMore()
				})
			})
		})
	})
}

func (a *App) pageTitle() string {
	switch {
	case a.Query.Scope == domain.ScopeRecentOpened && a.Query.Type == "" && a.Query.CollectionID == "" && a.Query.TagID == "":
		return "最近访问"
	case a.Query.Scope == domain.ScopeRecentAdded && a.Query.Type == "" && a.Query.CollectionID == "" && a.Query.TagID == "":
		return "最近收藏"
	case a.Query.Scope == domain.ScopeMissing && a.Query.Type == "" && a.Query.CollectionID == "" && a.Query.TagID == "":
		return "失效文件"
	case a.Query.Scope == domain.ScopeTrash && a.Query.Type == "" && a.Query.CollectionID == "" && a.Query.TagID == "":
		return "回收站"
	case a.Query.Type != "" && a.Query.CollectionID == "" && a.Query.TagID == "":
		return a.Query.Type.String()
	case a.Query.CollectionID != "" && a.Query.Type == "" && a.Query.TagID == "":
		return a.collectionName(a.Query.CollectionID)
	case a.Query.TagID != "" && a.Query.Type == "" && a.Query.CollectionID == "":
		return "#" + a.tagName(a.Query.TagID)
	case a.Query.Type != "" || a.Query.CollectionID != "" || a.Query.TagID != "" || a.Query.Scope != "":
		return "筛选结果"
	case strings.TrimSpace(a.Keyword.Get()) != "":
		return "搜索结果"
	default:
		return "全部资源"
	}
}

func (a *App) pageSubtitle() string {
	if strings.TrimSpace(a.Keyword.Get()) == "" && !a.hasFilters() {
		return fmt.Sprintf("共 %d 个资源", a.Counts.Total)
	}
	return a.resultSummary()
}

func (a *App) contentHeader() {
	ui.Row().Style(headerStyle).Children(func() {
		ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
			ui.Text(a.bound(func() string {
				// The title follows both the query and the text being typed:
				// a keyword with no filter is called a search result, and
				// nothing else is.
				if strings.TrimSpace(a.Keyword.Get()) != "" && a.Query.Type == "" && a.Query.CollectionID == "" && a.Query.TagID == "" {
					return "搜索结果"
				}
				return a.pageTitle()
			})).Style(titleStyle)
			subtitle := a.bound(a.pageSubtitle)
			if a.Searching != nil {
				searching := a.Searching
				subtitle = func() string {
					if searching.Get() && (a.searchSlow() || !a.shownPage) {
						return "正在搜索…"
					}
					return a.bound(a.pageSubtitle)()
				}
			}
			ui.Text(subtitle).Style(subtitleStyle)
		})
		ui.Show(a.bound(func() bool {
			return a.Detail != nil && !a.InspectorOpen.Get()
		}), func() {
			b := iconButton("panel-right", "显示详情")
			b.OnClick(func() { a.toggleInspector() })
		})
		a.viewToggle()
		a.sortButton()
		a.headerAction()
		more := iconButton("ellipsis", "更多操作")
		more.PopoverMenuButton(func(m *ui.Menu) {
			if a.Query.Scope == domain.ScopeTrash {
				m.Item("清空回收站…").Danger().Disabled(a.Busy.Peek()).OnClick(func() {
					a.askEmptyTrash()
				})
				m.Separator()
			}
			m.Item("数据管理…").Disabled(a.Busy.Peek() || a.Maintaining.Peek() != "").OnClick(func() {
				a.DataMessage.Set("")
				a.ManagingData.Set(true)
			})
			m.Item("快速收藏").Disabled(a.Quick == nil || a.OpenQuick == nil).OnClick(func() {
				a.OpenQuick()
			})
			m.Separator()
			m.Item("重新加载").Disabled(a.Searching.Peek() || a.Busy.Peek()).OnClick(func() {
				a.reload()
			})
		})
	})
}

// headerAction is the single high-emphasis action of the header. In the
// recycle bin, adding a record would save it out of sight, so the action is
// emptying the bin instead; everywhere else it is the add menu.
func (a *App) headerAction() {
	ui.Dynamic(func() {
		if a.bound(func() domain.Scope { return a.Query.Scope })() == domain.ScopeTrash {
			empty := secondaryAction("清空回收站", "trash-2")
			empty.OnClick(func() { a.askEmptyTrash() })
			return
		}
		a.addButton()
	})
}

// sortButton shows and changes the list order. The order is part of the query,
// so changing it reads the first page of the same filters in the new order.
func (a *App) sortButton() {
	b := ui.Button("").Style(
		s.Padding(6, 10), s.Radius(8), s.Gap(6), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	)
	b.Label(a.bound(func() string { return "排序：" + a.sortLabel() }))
	b.Children(func() {
		ui.Icon(icon("sliders-horizontal")).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
		ui.Text(a.bound(func() string { return a.sortLabel() })).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
	b.PopoverMenuButton(func(m *ui.Menu) {
		m.Item("按添加时间").OnClick(func() { a.chooseSort(domain.SortAdded) })
		m.Item("按最近访问").OnClick(func() { a.chooseSort(domain.SortOpened) })
		m.Item("按名称").OnClick(func() { a.chooseSort(domain.SortName) })
	})
}

func (a *App) viewToggle() {
	ui.Row().Style(viewToggleStyle).Children(func() {
		for _, mode := range []struct {
			mode ViewMode
			icon string
			name string
		}{
			{ViewModeList, "list", "列表视图"},
			{ViewModeGrid, "layout-grid", "网格视图"},
		} {
			mode := mode
			b := ui.ButtonBase().Label(mode.name)
			b.Style(viewToggleButtonBase,
				s.When(func() bool { return a.ViewMode.Get() == mode.mode }, s.Background(s.Palette.Surface)))
			b.Children(func() {
				col := s.Palette.TextMuted
				ui.Icon(icon(mode.icon)).Style(
					s.Width(16), s.Height(16),
					s.TextColor(func() s.Color {
						if a.ViewMode.Get() == mode.mode {
							return s.Palette.Accent
						}
						return col
					}),
				)
			})
			b.OnClick(func() { a.toggleViewMode(mode.mode) })
		}
	})
}

func (a *App) addButton() ui.Element {
	b := primaryAction("添加", "plus")
	b.PopoverMenuButton(a.buildAddMenu)
	return b
}

func (a *App) searchBar() {
	c := ui.Current()
	mod := ui.Ctrl
	if runtime.GOOS == "darwin" {
		mod = ui.Cmd
	}
	ui.Shortcut(mod, ui.KeyF, func() {
		if a.Search.Valid() {
			a.Search.Focus()
		}
	})
	ui.Row().Style(searchBarStyle).Children(func() {
		search := ui.SearchField(a.Keyword).
			Placeholder("筛选当前列表：名称、路径、网址或备注").Label("搜索收藏").
			Tooltip("在当前视图中筛选 · 按 " + searchHint() + " 聚焦").Style(searchFieldStyle)
		search.Ref(&a.Search)
		ui.Spacer()
		filter := ui.Button("").Label("筛选").Style(
			s.Padding(6, 10), s.Radius(8), s.Gap(6),
			s.BorderWidth(1),
			s.BorderColor(func() s.Color {
				if a.hasFilters() {
					return s.Palette.Accent.Alpha(0.45)
				}
				return s.Palette.Border
			}),
		)
		filter.Children(func() {
			ui.Icon(icon("sliders-horizontal")).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted))
			ui.Text("筛选").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.Show(a.bound(func() bool { return a.activeFilterCount() > 0 }), func() {
				ui.Badge(a.bound(func() string { return fmt.Sprint(a.activeFilterCount()) })).Style(
					s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText),
				)
			})
		})
		filter.OnClick(func() {
			a.FilterOpen.Set(!a.FilterOpen.Peek())
		})
		ui.Text(searchHint()).Style(s.FontSize(10), s.TextColor(palette.TextFaint))
		ui.PopoverBase(filter, a.FilterOpen, func(panel ui.Element) {
			panel.Style(
				s.Padding(14), s.Radius(12), s.Background(s.Palette.Surface),
				s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				s.Shadow(s.BoxShadow{Y: 10, Blur: 28, Color: s.RGBA(0, 0, 0, 0.16)}),
			)
			panel.Children(func() {
				ui.Text("筛选").Style(s.FontSize(14), s.FontWeight(s.Semibold))
				ui.Text("条件之间取交集，可与关键词一起使用。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				a.filterSelect("类型", "type", a.typeChoices(), a.typeFilterSignal())
				a.filterSelect("集合", "collection", a.collectionChoices(), a.collectionFilterSignal())
				a.filterSelect("标签", "tag", a.tagChoices(), a.tagFilterSignal())
				ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
					ui.Show(a.bound(a.hasFilters), func() {
						ui.Button("清除全部").OnClick(func() {
							a.chooseNothing()
						})
					})
					ui.Button("完成").OnClick(func() {
						a.FilterOpen.Set(false)
					})
				})
			})
		})
	})
	// A paused keyword starts its query once the pause ended, in the frame
	// the timer wakes rather than in whichever repaint happens next. A Watch
	// is where a change may start work: its apply runs as a handler does.
	ui.Watch(func() string { return strings.TrimSpace(a.Keyword.Get()) }, func(current, prev string) {
		if current == prev {
			return
		}
		a.typingAt = c.Now()
		if a.typingTimer != nil {
			a.typingTimer()
		}
		a.typingTimer = c.After(queryPause, func() {
			a.typingTimer = nil
			if a.keywordPending() {
				a.startSearch()
				a.bump()
			}
		})
	})
}

// typeFilterSignal, collectionFilterSignal and tagFilterSignal are the query's
// dimensions as selectors bind them. They are written from the query, so a
// choice made in the navigation shows in the popover too.
func (a *App) typeFilterSignal() *ui.Signal[string] {
	if a.typeFilter == nil {
		a.typeFilter = ui.NewSignal(string(a.Query.Type))
	}
	return a.typeFilter
}

func (a *App) collectionFilterSignal() *ui.Signal[string] {
	if a.collectionFilter == nil {
		a.collectionFilter = ui.NewSignal(a.Query.CollectionID)
	}
	return a.collectionFilter
}

func (a *App) tagFilterSignal() *ui.Signal[string] {
	if a.tagFilter == nil {
		a.tagFilter = ui.NewSignal(a.Query.TagID)
	}
	return a.tagFilter
}

func (a *App) activeFilterCount() int {
	count := 0
	if a.Query.Type != "" {
		count++
	}
	if a.Query.CollectionID != "" {
		count++
	}
	if a.Query.TagID != "" {
		count++
	}
	if strings.TrimSpace(a.Keyword.Get()) != "" {
		count++
	}
	return count
}

func (a *App) activeFilters() {
	ui.Row().Style(s.Padding(0, 24, 4, 24), s.Gap(6), s.Wrap(true)).Children(func() {
		ui.Show(a.bound(func() bool { return a.Query.Type != "" }), func() {
			removableChip(a.bound(func() string { return "类型：" + a.Query.Type.String() }), "移除类型筛选", func() { a.clearFilter("type") })
		})
		ui.Show(a.bound(func() bool { return a.Query.CollectionID != "" }), func() {
			removableChip(a.bound(func() string { return "集合：" + a.collectionName(a.Query.CollectionID) }), "移除集合筛选", func() { a.clearFilter("collection") })
		})
		ui.Show(a.bound(func() bool { return a.Query.TagID != "" }), func() {
			removableChip(a.bound(func() string { return "标签：#" + a.tagName(a.Query.TagID) }), "移除标签筛选", func() { a.clearFilter("tag") })
		})
		ui.Show(a.bound(func() bool { return strings.TrimSpace(a.Keyword.Get()) != "" }), func() {
			removableChip(a.bound(func() string { return "搜索：" + a.Keyword.Get() }), "移除关键词", func() { a.clearSearchKeyword() })
		})
		ui.Button("清除全部").OnClick(func() {
			a.chooseNothing()
		})
	})
}

// hasSelection follows the batch selection. One chosen record needs no bar:
// its actions live in the inspector and the context menu, and a bar over a
// single row would only push the list down. The bar appears once the
// selection is a batch.
func (a *App) hasSelection() bool {
	a.ensureSignals()
	return a.Selected.Len() > 1
}

// selectionBar is the batch action bar: it appears while several records (or
// one) are chosen, names the count, and offers the operations that apply to
// the whole selection.
func (a *App) selectionBar() {
	ui.Row().Style(s.Padding(0, 24, 6, 24), s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
		ui.Text(a.bound(func() string {
			return fmt.Sprintf("已选择 %d 项", a.Selected.Len())
		})).Style(s.FontSize(12), s.FontWeight(s.Semibold))
		tags := secondaryAction("分配标签…", "tag")
		tags.OnClick(func() { a.openBatchTags() })
		collections := secondaryAction("分配集合…", "library")
		collections.OnClick(func() { a.openBatchCollections() })
		refresh := secondaryAction("刷新状态", "refresh-cw")
		refresh.OnClick(func() { a.batchRefresh() })
		remove := secondaryAction("移入回收站", "trash-2")
		remove.Style(s.TextColor(s.Palette.Danger))
		remove.OnClick(func() { a.batchRemove() })
		ui.Button("清除选择").OnClick(func() { a.selectResource("") })
	})
}

func (a *App) feedback() {
	ui.Show(a.bound(func() bool { return a.Notice.Get() != "" }), func() {
		a.statusBar(a.Notice, a.bound(func() bool { return false }), func() { a.Notice.Set("") })
	})
	ui.Show(a.bound(func() bool { return a.SearchError.Get() != "" }), func() {
		a.statusBar(a.SearchError, a.bound(func() bool { return true }), func() { a.SearchError.Set("") })
	})
	ui.Show(a.bound(func() bool { return a.Maintaining.Get() != "" }), func() {
		ui.Row().Style(s.Padding(0, 24, 6, 24), s.Gap(8)).Children(func() {
			ui.Spinner()
			ui.Text(a.Maintaining).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
	})
}

func (a *App) statusBar[V ui.StringValue](text V, danger func() bool, close func()) {
	ui.Row().Style(statusBarStyle).Children(func() {
		ui.Icon(icon("alert-triangle")).Style(
			s.Width(14), s.Height(14),
			s.TextColor(func() s.Color {
				if danger() {
					return s.Palette.Danger
				}
				return s.Palette.Success
			}),
		)
		ui.Text(text).Style(s.Grow(1), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		b := iconButton("x", "关闭提示")
		b.OnClick(close)
	})
}

func (a *App) contentBody() {
	// The placeholder waits for searchPlaceholderDelay, so a fast local query
	// leaves the page on screen instead of flashing skeletons on every
	// navigation click. The first read has no page to keep, so it shows the
	// placeholder at once.
	loading := a.bound(func() bool {
		return a.Searching.Get() && len(a.Items) == 0 && (a.searchSlow() || !a.shownPage)
	})
	empty := a.bound(func() bool { return !loading() && len(a.Items) == 0 })
	scopeEmpty := a.bound(func() bool {
		return empty() && a.shownPage && a.Query.Scope != "" &&
			strings.TrimSpace(a.Keyword.Get()) == "" &&
			a.Query.Type == "" && a.Query.CollectionID == "" && a.Query.TagID == ""
	})
	filtered := a.bound(func() bool { return empty() && !scopeEmpty() && a.shownPage && a.filteredPage() })
	library := a.bound(func() bool { return empty() && !scopeEmpty() && !filtered() })
	rows := a.bound(func() bool { return !loading() && !empty() })
	ui.Show(loading, func() {
		a.loadingRows()
	})
	ui.Show(scopeEmpty, func() {
		a.emptyScope()
	})
	ui.Show(filtered, func() {
		a.emptyResult()
	})
	ui.Show(library, func() {
		a.emptyLibrary()
	})
	ui.Show(rows, func() {
		ui.Dynamic(func() {
			if a.ViewMode.Get() == ViewModeGrid {
				a.gridView()
				return
			}
			a.listView()
		})
	})
}

func (a *App) emptyLibrary() {
	ui.Column().Style(emptyStateStyle).Children(func() {
		ui.Box().Style(s.Width(64), s.Height(64), s.Radius(18), s.Background(palette.Chip), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(icon("layers")).Style(s.Width(30), s.Height(30), s.TextColor(s.Palette.Accent))
		})
		ui.Text("收藏你的第一个资源").Style(s.FontSize(18), s.FontWeight(s.Semibold))
		ui.Text("添加文件、文件夹或网址，之后用一个搜索框就能找到。").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Gap(8)).Children(func() {
			a.addButton()
			quick := secondaryAction("快速收藏", "zap")
			quick.OnClick(func() {
				if a.OpenQuick != nil && a.Quick != nil {
					a.OpenQuick()
				}
			})
		})
	})
}

func (a *App) emptyResult() {
	ui.Column().Style(emptyStateStyle).Children(func() {
		ui.Box().Style(s.Width(54), s.Height(54), s.Radius(16), s.Background(palette.Chip), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(icon("search")).Style(s.Width(24), s.Height(24), s.TextColor(s.Palette.TextMuted))
		})
		ui.Text("没有找到匹配的资源").Style(s.FontSize(18), s.FontWeight(s.Semibold))
		ui.Text("换个关键词，或清除筛选后再看。").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		ui.Button("清除筛选").OnClick(func() {
			a.chooseNothing()
		})
	})
}

// emptyScope names a common view that holds nothing, with the action that
// makes it useful: the recycle bin says how deletion works, the missing view
// says a record is checked on demand rather than by scanning the disk.
func (a *App) emptyScope() {
	iconName := a.bound(func() string {
		switch a.Query.Scope {
		case domain.ScopeMissing:
			return "alert-triangle"
		case domain.ScopeTrash:
			return "trash-2"
		case domain.ScopeRecentOpened:
			return "zap"
		default:
			return "plus"
		}
	})
	title := a.bound(func() string {
		switch a.Query.Scope {
		case domain.ScopeRecentOpened:
			return "还没有访问记录"
		case domain.ScopeRecentAdded:
			return "最近 30 天没有新增收藏"
		case domain.ScopeMissing:
			return "没有失效文件"
		case domain.ScopeTrash:
			return "回收站是空的"
		default:
			return "这里还没有内容"
		}
	})
	hint := a.bound(func() string {
		switch a.Query.Scope {
		case domain.ScopeRecentOpened:
			return "打开一个收藏后，它会出现在这里。"
		case domain.ScopeRecentAdded:
			return "新收藏的资源会出现在这里。"
		case domain.ScopeMissing:
			return "收藏不会被自动扫描；在详情里刷新状态，失效的记录会集中到这里。"
		case domain.ScopeTrash:
			return "删除的收藏会先进入回收站，可以恢复；原始文件不会被改动。"
		default:
			return "换个视图或清除筛选后再看。"
		}
	})
	ui.Column().Style(emptyStateStyle).Children(func() {
		ui.Box().Style(s.Width(54), s.Height(54), s.Radius(16), s.Background(palette.Chip), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Dynamic(func() {
				ui.Icon(icon(iconName())).Style(s.Width(24), s.Height(24), s.TextColor(s.Palette.TextMuted))
			})
		})
		ui.Text(title).Style(s.FontSize(18), s.FontWeight(s.Semibold))
		ui.Text(hint).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
}

func (a *App) loadingRows() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20, 24), s.Gap(8)).Children(func() {
		for range 3 {
			ui.Row().Style(skeletonRowStyle).Children(func() {
				ui.Box().Style(s.Width(36), s.Height(36), s.Radius(10), skeletonBoxStyle)
				ui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
					ui.Box().Style(s.Height(10), s.Width(s.Percent(42)), s.Radius(4), skeletonBoxStyle)
					ui.Box().Style(s.Height(8), s.Width(s.Percent(68)), s.Radius(4), skeletonBoxStyle)
				})
			})
		}
	})
}

func (a *App) listView() {
	a.ensureSignals()
	a.followChosen()
	a.followSelection()
	list := ui.List(
		tracked(a, func() []domain.Resource { return a.Items }),
		func(item domain.Resource) string { return item.ID },
		func(item domain.Resource, r ui.ListRow) { a.listRow(item, r) },
	)
	list.Style(listStyle).
		RowStyle(listRowStyle).
		RowHeight(54).
		RowLabel(func(item domain.Resource) string { return item.Name }).
		Label("资源列表").
		SelectMany(a.Selected).
		MenuKeepsSelection().
		OnActivate(func(item domain.Resource) { a.openResource(item.ID) })
}

func (a *App) listRow(item domain.Resource, r ui.ListRow) {
	// The row's element is what the context menu and the selection sit on. A
	// right click chooses the record the menu then acts on; it is done from
	// the press, not from the menu's build, because a menu's build runs while
	// the view is being made, where a signal must not be written.
	r.Element().
		OnMenuPress(func(ui.Point) { a.selectForMenu(item.ID) }).
		ContextMenu(func(m *ui.Menu) {
			a.resourceMenu(m, item)
		})
	ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Grow(1)).Children(func() {
		typeTile(item.Type, 36)
		ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
			name := ui.Text(item.Name).Style(
				s.FontSize(13), s.FontWeight(s.Medium), s.NoWrap(true),
				s.TextColor(func() s.Color {
					if r.Selected() {
						return s.Palette.AccentText
					}
					return s.Palette.Text
				}),
			)
			name.Tooltip(item.Name)
			location := item.Path
			if location == "" {
				location = item.URI
			}
			loc := ui.Text(location).Style(
				s.FontSize(11), s.NoWrap(true),
				s.TextColor(func() s.Color {
					if r.Selected() {
						return s.Palette.AccentText.Alpha(0.72)
					}
					return s.Palette.TextMuted
				}),
			)
			loc.Tooltip(location)
		})
		ui.Column().Style(s.Gap(4), s.Align(s.End)).Children(func() {
			typeLabel(item.Type, func() s.Color {
				if r.Selected() {
					return s.Palette.AccentText.Alpha(0.72)
				}
				return s.Palette.TextMuted
			})
			statusChip(item.Status)
		})
	})
}

func typeLabel(typ domain.Type, color func() s.Color) {
	ui.Text(typ.String()).Style(s.FontSize(10), s.NoWrap(true), s.TextColor(color))
}

func (a *App) gridView() {
	a.ensureSignals()
	a.followChosen()
	a.followSelection()
	grid := ui.GridView(
		tracked(a, func() []domain.Resource { return a.Items }),
		func(item domain.Resource) string { return item.ID },
		func(item domain.Resource, r ui.ListRow) { a.gridCard(item, r) },
	)
	grid.Style(gridStyle).
		CellSize(205, 218).
		ItemLabel(func(item domain.Resource) string { return item.Name }).
		Label("资源网格").
		SelectMany(a.Selected).
		MenuKeepsSelection().
		OnActivate(func(item domain.Resource) { a.openResource(item.ID) })
}

func (a *App) gridCard(item domain.Resource, r ui.ListRow) {
	// The card's element carries the menu and the chosen look, so the grid
	// styles a chosen cell itself and the pointer's hover reaches the card.
	el := r.Element()
	el.Style(s.Of(gridCardStyle,
		s.When(func() bool { return r.Selected() }, s.BorderWidth(2), s.BorderColor(s.Palette.Accent))))
	// A right click chooses the card the menu then acts on, as a list row
	// does: OnMenuPress runs before the menu is made, as a handler.
	el.OnMenuPress(func(ui.Point) { a.selectForMenu(item.ID) })
	el.ContextMenu(func(m *ui.Menu) {
		a.resourceMenu(m, item)
	})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(0)).Children(func() {
		ui.Box().Style(
			s.Height(146), s.Radius(8), s.Background(s.Palette.SurfacePressed),
			s.Overflow(s.Clip), s.Width(s.Fill),
		).Children(func() {
			sig := a.thumbSignal(item.ID)
			ui.Dynamic(func() {
				// This record's own revision is what a decoded preview bumps;
				// the first pass queues the decode and shows the type.
				sig.Get()
				if bitmap := a.ensureThumbnail(item); bitmap != nil {
					ui.Image(bitmap).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(8))
					return
				}
				svg, fg, _ := typeVisual(item.Type)
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(5)).Children(func() {
					ui.Icon(svg).Style(s.Width(34), s.Height(34), s.TextColor(fg), s.Opacity(0.75))
					ui.Text(item.Type.String()).Style(s.FontSize(10), s.TextColor(palette.TextFaint))
				})
			})
		})
		ui.Column().Style(s.Gap(2), s.Padding(7, 2, 0, 2)).Children(func() {
			name := ui.Text(item.Name).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.NoWrap(true))
			name.Tooltip(item.Name)
			location := item.Path
			if location == "" {
				location = item.URI
			}
			loc := ui.Text(location).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
			loc.Tooltip(location)
		})
		ui.Row().Style(s.Padding(7, 2, 0, 2), s.Gap(4)).Children(func() {
			ui.Text(item.Type.String()).Style(s.FontSize(10), s.TextColor(palette.TextFaint), s.Grow(1), s.NoWrap(true))
			statusChip(item.Status)
		})
	})
}

// resourceMenu is the one quick-action menu shared by list rows and grid
// cards. Its closures capture the clicked record, not the current detail.
func (a *App) resourceMenu(m *ui.Menu, item domain.Resource) {
	// A record in the recycle bin offers only what applies to it: bringing it
	// back, or the explicit confirmation that removes it for good.
	if item.DeletedAt != nil {
		m.Item("恢复").OnClick(func() {
			a.restoreResource(item.ID)
		})
		m.Separator()
		m.Item("永久删除…").Danger().OnClick(func() {
			a.confirmPurge(item.ID, item.Name)
		})
		return
	}
	// A right click on one of several chosen rows acts on the whole
	// selection, as the batch bar does.
	if a.Selected != nil && a.Selected.PeekHas(item.ID) && a.Selected.PeekLen() > 1 {
		m.Item("分配标签…").OnClick(func() { a.openBatchTags() })
		m.Item("分配集合…").OnClick(func() { a.openBatchCollections() })
		m.Item("刷新状态").OnClick(func() { a.batchRefresh() })
		m.Separator()
		m.Item("移入回收站").Danger().OnClick(func() { a.batchRemove() })
		return
	}
	// The record is brought into the selection by the press that opened the
	// menu, so the inspector already matches what the items act on.
	m.Item("打开").OnClick(func() {
		a.openResource(item.ID)
	})
	if !item.Type.Link() {
		m.Item("定位").OnClick(func() {
			a.revealResource(item.ID)
		})
	}
	m.Separator()
	m.Item("编辑…").OnClick(func() {
		a.editResource(item)
	})
	m.Separator()
	m.Item("刷新状态").OnClick(func() {
		a.refreshResource(item.ID)
	})
	if !item.Type.Link() {
		m.Item("重新定位…").OnClick(func() {
			a.relocateResource(item.ID, item.Type == domain.TypeFolder)
		})
	}
	m.Separator()
	m.Item("删除").Danger().OnClick(func() {
		a.removeResource(item.ID)
	})
}
