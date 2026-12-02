package ui

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/wyl001/larder/internal/domain"

	"github.com/egoist/mygo/ui"
)

// content draws the work area: title, the one search entry, filters, and the
// list or grid. It is the visual center of the window.
func (a *App) content(c *ui.Context, t themeTokens) {
	ui.Column(c).Grow(1).FillHeight().Background(t.Theme.Background).Children(func() {
		a.contentHeader(c, t)
		a.searchBar(c, t)
		if a.hasFilters() {
			a.activeFilters(c, t)
		}
		a.feedback(c, t)
		ui.Column(c).Grow(1).Children(func() {
			a.contentBody(c, t)
		})
		if a.hasMore() {
			ui.Row(c).Justify(ui.Center).Padding(0, 0, 12, 0).Children(func() {
				if ui.Button(c, "加载更多").Disabled(a.Searching || a.Busy).Clicked() {
					a.loadMore()
				}
			})
		}
	})
}

func (a *App) pageTitle() string {
	switch {
	case a.Query.Type != "" && a.Query.CollectionID == "" && a.Query.TagID == "":
		return a.Query.Type.String()
	case a.Query.CollectionID != "" && a.Query.Type == "" && a.Query.TagID == "":
		return a.collectionName(a.Query.CollectionID)
	case a.Query.TagID != "" && a.Query.Type == "" && a.Query.CollectionID == "":
		return "#" + a.tagName(a.Query.TagID)
	case a.Query.Type != "" || a.Query.CollectionID != "" || a.Query.TagID != "":
		return "筛选结果"
	case strings.TrimSpace(a.Keyword) != "":
		return "搜索结果"
	default:
		return "全部资源"
	}
}

func (a *App) pageSubtitle() string {
	if strings.TrimSpace(a.Keyword) == "" && !a.hasFilters() {
		return fmt.Sprintf("共 %d 个资源", a.Counts.Total)
	}
	return a.resultSummary()
}

func (a *App) contentHeader(c *ui.Context, t themeTokens) {
	ui.Row(c).Height(72).Padding(20, 24).Gap(16).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			title := a.pageTitle()
			if strings.TrimSpace(a.Keyword) != "" && a.Query.Type == "" && a.Query.CollectionID == "" && a.Query.TagID == "" {
				title = "搜索结果"
			}
			ui.Text(c, title).FontSize(23).FontWeight(600).SingleLine()
			subtitle := a.pageSubtitle()
			if a.Searching && (a.searchSlow(c.Now()) || !a.shownPage) {
				subtitle = "正在搜索…"
			}
			ui.Text(c, subtitle).FontSize(12).TextColor(t.Theme.TextMuted).SingleLine()
		})
		if a.Detail != nil && !a.InspectorOpen {
			if b := iconButton(c, t, "panel-right", "显示详情"); b.Clicked() {
				a.toggleInspector()
			}
		}
		a.viewToggle(c, t)
		a.addButton(c, t)
		more := iconButton(c, t, "ellipsis", "更多操作")
		more.PopoverMenuButton(func(m *ui.Menu) {
			if m.Item("数据管理…").Disabled(a.Busy || a.Maintaining != "").Chosen() {
				a.DataMessage = ""
				a.ManagingData = true
			}
			if m.Item("快速收藏").Disabled(a.Quick == nil || a.OpenQuick == nil).Chosen() {
				a.OpenQuick()
			}
			m.Separator()
			if m.Item("重新加载").Disabled(a.Searching || a.Busy).Chosen() {
				a.reload()
			}
		})
	})
}

func (a *App) viewToggle(c *ui.Context, t themeTokens) {
	ui.Row(c).Padding(2).Radius(9).Background(t.Chip).Gap(1).Children(func() {
		for _, mode := range []struct {
			mode ViewMode
			icon string
			name string
		}{
			{ViewModeList, "list", "列表视图"},
			{ViewModeGrid, "layout-grid", "网格视图"},
		} {
			b := ui.ButtonBase(c).Label(mode.name).Size(28, 28).Center().Radius(7)
			if a.ViewMode == mode.mode {
				b.Background(t.Theme.Surface)
			} else if b.Hovered() {
				b.Background(t.RowHover)
			}
			b.Children(func() {
				col := t.Theme.TextMuted
				if a.ViewMode == mode.mode {
					col = t.Theme.Accent
				}
				ui.Icon(c, icon(mode.icon)).Size(16, 16).TextColor(col)
			})
			if b.Clicked() {
				a.toggleViewMode(mode.mode)
			}
		}
	})
}

func (a *App) addButton(c *ui.Context, t themeTokens) ui.Element {
	b := primaryAction(c, "添加", "plus")
	b.PopoverMenuButton(a.buildAddMenu)
	return b
}

func (a *App) searchBar(c *ui.Context, t themeTokens) {
	mod := ui.Ctrl
	if runtime.GOOS == "darwin" {
		mod = ui.Cmd
	}
	if c.Shortcut(mod, ui.KeyF) {
		a.SearchHandle.Focus(c)
	}
	ui.Row(c).Padding(4, 24).Gap(8).Children(func() {
		search := ui.SearchField(c, &a.Keyword).
			Label("搜索收藏").
			Placeholder("搜索名称、路径、网址或备注").
			Tooltip("按 "+searchHint()+" 聚焦搜索").
			Padding(7, 11).Radius(9).
			Background(t.Theme.Surface).Border(1, t.Theme.Border).
			Grow(1).MaxWidth(560)
		search.Bind(&a.SearchHandle)
		if a.Keyword != a.lastKeyword {
			a.lastKeyword = a.Keyword
			a.typingAt = c.Now()
		}
		ui.Spacer(c)
		filter := ui.Button(c, "").Label("筛选").Padding(6, 10).Radius(8).Gap(6)
		if a.hasFilters() {
			filter.Border(1, t.Theme.Accent.Alpha(0.45))
		} else {
			filter.Border(1, t.Theme.Border)
		}
		filter.Children(func() {
			ui.Icon(c, icon("sliders-horizontal")).Size(15, 15).TextColor(t.Theme.TextMuted)
			ui.Text(c, "筛选").FontSize(12).TextColor(t.Theme.TextMuted)
			if n := a.activeFilterCount(); n > 0 {
				ui.Badge(c, fmt.Sprint(n)).Background(t.Theme.Accent).TextColor(t.Theme.AccentText)
			}
		})
		if filter.Clicked() {
			a.FilterOpen = !a.FilterOpen
		}
		ui.Text(c, searchHint()).FontSize(10).TextColor(t.TextFaint)
		ui.PopoverBase(c, filter, &a.FilterOpen, func(panel ui.Element) {
			panel.Padding(14).Radius(12).Background(t.Theme.Surface).Border(1, t.Theme.Border).
				Shadow(0, 10, 28, 0, ui.RGBA(0, 0, 0, 0.16)).Children(func() {
				ui.Text(c, "筛选").FontSize(14).FontWeight(600)
				ui.Text(c, "条件之间取交集，可与关键词一起使用。").FontSize(11).TextColor(t.Theme.TextMuted)
				filterSelect(c, a, "类型", a.typeChoices(), &a.Query.Type)
				filterSelect(c, a, "集合", a.collectionChoices(), &a.Query.CollectionID)
				filterSelect(c, a, "标签", a.tagChoices(), &a.Query.TagID)
				ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
					if a.hasFilters() {
						if ui.Button(c, "清除全部").Clicked() {
							a.chooseNothing()
						}
					}
					if ui.Button(c, "完成").Clicked() {
						a.FilterOpen = false
					}
				})
			})
		})
	})
	// A paused keyword starts its query from a frame after the pause: the
	// request is repeated every frame until it is due, so a rebuild caused by
	// something else cannot lose it.
	if a.keywordPending() {
		if wait := queryPause - c.Now().Sub(a.typingAt); wait > 0 {
			c.After(wait)
		} else {
			a.startSearch()
		}
	}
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
	if strings.TrimSpace(a.Keyword) != "" {
		count++
	}
	return count
}

func (a *App) activeFilters(c *ui.Context, t themeTokens) {
	ui.Row(c).Padding(0, 24, 4, 24).Gap(6).Wrap().Children(func() {
		if a.Query.Type != "" {
			removableChip(c, t, "类型："+a.Query.Type.String(), "移除类型筛选", func() { a.clearFilter("type") })
		}
		if a.Query.CollectionID != "" {
			removableChip(c, t, "集合："+a.collectionName(a.Query.CollectionID), "移除集合筛选", func() { a.clearFilter("collection") })
		}
		if a.Query.TagID != "" {
			removableChip(c, t, "标签：#"+a.tagName(a.Query.TagID), "移除标签筛选", func() { a.clearFilter("tag") })
		}
		if strings.TrimSpace(a.Keyword) != "" {
			removableChip(c, t, "搜索："+a.Keyword, "移除关键词", func() { a.clearSearchKeyword() })
		}
		if ui.Button(c, "清除全部").Clicked() {
			a.chooseNothing()
		}
	})
}

func (a *App) feedback(c *ui.Context, t themeTokens) {
	if a.Notice != "" {
		a.statusBar(c, t, a.Notice, false, func() { a.Notice = "" })
	}
	if a.SearchError != "" {
		a.statusBar(c, t, a.SearchError, true, func() { a.SearchError = "" })
	}
	if a.Maintaining != "" {
		ui.Row(c).Padding(0, 24, 6, 24).Gap(8).Children(func() {
			ui.Spinner(c)
			ui.Text(c, a.Maintaining).FontSize(11).TextColor(t.Theme.TextMuted)
		})
	}
}

func (a *App) statusBar(c *ui.Context, t themeTokens, text string, danger bool, close func()) {
	ui.Row(c).Padding(0, 24, 6, 24).Gap(8).Children(func() {
		col := t.Theme.Success
		if danger {
			col = t.Theme.Danger
		}
		ui.Icon(c, icon("alert-triangle")).Size(14, 14).TextColor(col)
		ui.Text(c, text).Grow(1).FontSize(11).TextColor(t.Theme.TextMuted)
		if b := iconButton(c, t, "x", "关闭提示"); b.Clicked() {
			close()
		}
	})
}

func (a *App) contentBody(c *ui.Context, t themeTokens) {
	// The placeholder waits for searchPlaceholderDelay, so a fast local query
	// leaves the page on screen instead of flashing skeletons on every
	// navigation click. The first read has no page to keep, so it shows the
	// placeholder at once.
	if a.Searching && len(a.Items) == 0 && (a.searchSlow(c.Now()) || !a.shownPage) {
		a.loadingRows(c, t)
		return
	}
	if len(a.Items) == 0 {
		if a.shownPage && a.filteredPage() {
			a.emptyResult(c, t)
			return
		}
		a.emptyLibrary(c, t)
		return
	}
	if a.ViewMode == ViewModeGrid {
		a.gridView(c, t)
		return
	}
	a.listView(c, t)
}

func (a *App) emptyLibrary(c *ui.Context, t themeTokens) {
	ui.Column(c).Fill().Center().Gap(10).Padding(0, 0, 40, 0).Children(func() {
		ui.Box(c).Size(64, 64).Radius(18).Background(t.Chip).Center().Children(func() {
			ui.Icon(c, icon("layers")).Size(30, 30).TextColor(t.Theme.Accent)
		})
		ui.Text(c, "收藏你的第一个资源").FontSize(18).FontWeight(600)
		ui.Text(c, "添加文件、文件夹或网址，之后用一个搜索框就能找到。").FontSize(12).TextColor(t.Theme.TextMuted)
		ui.Row(c).Gap(8).Children(func() {
			a.addButton(c, t)
			quick := secondaryAction(c, t, "快速收藏", "zap")
			if quick.Clicked() && a.OpenQuick != nil && a.Quick != nil {
				a.OpenQuick()
			}
		})
	})
}

func (a *App) emptyResult(c *ui.Context, t themeTokens) {
	ui.Column(c).Fill().Center().Gap(10).Padding(0, 0, 40, 0).Children(func() {
		ui.Box(c).Size(54, 54).Radius(16).Background(t.Chip).Center().Children(func() {
			ui.Icon(c, icon("search")).Size(24, 24).TextColor(t.Theme.TextMuted)
		})
		ui.Text(c, "没有找到匹配的资源").FontSize(18).FontWeight(600)
		ui.Text(c, "换个关键词，或清除筛选后再看。").FontSize(12).TextColor(t.Theme.TextMuted)
		if ui.Button(c, "清除筛选").Clicked() {
			a.chooseNothing()
		}
	})
}

func (a *App) loadingRows(c *ui.Context, t themeTokens) {
	ui.Column(c).Fill().Padding(20, 24).Gap(8).Children(func() {
		for range 3 {
			ui.Row(c).Height(56).Padding(8).Radius(10).Background(t.Chip).Gap(10).Children(func() {
				ui.Box(c).Size(36, 36).Radius(10).Background(t.Theme.Surface)
				ui.Column(c).Grow(1).Gap(6).Children(func() {
					ui.Box(c).Height(10).WidthPercent(42).Radius(4).Background(t.Theme.Surface)
					ui.Box(c).Height(8).WidthPercent(68).Radius(4).Background(t.Theme.Surface)
				})
			})
		}
	})
}

func (a *App) listView(c *ui.Context, t themeTokens) {
	a.List.Key = func(i int) any { return a.Items[i].ID }
	a.List.Label = func(i int) string { return a.Items[i].Name }
	a.List.Selected = &a.chosenRow
	a.chosenRow = a.indexChosen()
	list := ui.List(c, &a.List, len(a.Items), func(i int) {
		a.listRow(c, t, i)
	}).Grow(1).Padding(12, 24).Gap(2).FocusRing(false)
	if list.Submitted() {
		a.open()
	}
	if row := a.chosenRow; row >= 0 && row < len(a.Items) {
		// The list writes the row the user chose into this same pointer, so
		// translate it to the record after the build, not before it.
		a.selectResource(a.Items[row].ID)
	}
}

func (a *App) listRow(c *ui.Context, t themeTokens, i int) {
	item := a.Items[i]
	selected := a.chosenRow == i
	textColor := t.Theme.Text
	muted := t.Theme.TextMuted
	if selected {
		textColor = t.Theme.AccentText
		muted = t.Theme.AccentText.Alpha(0.72)
	}
	row := ui.Row(c).Height(54).Padding(0, 10).Gap(10).AlignItems(ui.Center)
	if !selected {
		row.BorderWidth(0, 0, 1, 0).BorderColor(t.Hairline)
	}
	row.Children(func() {
		typeTile(c, t, item.Type, 36)
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			name := ui.Text(c, item.Name).FontSize(13).FontWeight(500).TextColor(textColor).SingleLine()
			name.Tooltip(item.Name)
			location := item.Path
			if location == "" {
				location = item.URI
			}
			loc := ui.Text(c, location).FontSize(11).TextColor(muted).SingleLine()
			loc.Tooltip(location)
		})
		ui.Column(c).Gap(4).AlignItems(ui.End).Children(func() {
			typeLabel(c, t, item.Type, muted)
			statusChip(c, t, item.Status)
		})
	})
	row.PopoverMenu(func(m *ui.Menu) {
		a.resourceMenu(m, item)
	})
}

func typeLabel(c *ui.Context, t themeTokens, typ domain.Type, color ui.Color) {
	ui.Text(c, typ.String()).FontSize(10).TextColor(color).SingleLine()
}

func (a *App) gridView(c *ui.Context, t themeTokens) {
	a.Grid.Key = func(i int) any { return a.Items[i].ID }
	a.Grid.Label = func(i int) string { return a.Items[i].Name }
	a.Grid.Selected = &a.chosenGrid
	a.chosenGrid = a.indexChosen()
	grid := ui.GridView(c, &a.Grid, len(a.Items), 205, 218, func(i int) {
		a.gridCard(c, t, i)
	}).Grow(1).Padding(12, 24).FocusRing(false)
	if grid.Submitted() {
		a.open()
	}
	if item := a.chosenGrid; item >= 0 && item < len(a.Items) {
		a.selectResource(a.Items[item].ID)
	}
}

func (a *App) gridCard(c *ui.Context, t themeTokens, i int) {
	item := a.Items[i]
	selected := a.chosenGrid == i
	card := ui.Column(c).Fill().Padding(8).Radius(12).Background(t.Theme.Surface).Border(1, t.Hairline)
	if card.Hovered() {
		card.Background(t.Theme.SurfaceHover)
	}
	if selected {
		card.Border(2, t.Theme.Accent)
	}
	card.Children(func() {
		thumb := ui.Box(c).Height(146).Radius(8).Background(t.Theme.SurfacePressed).Clip().FillWidth()
		thumb.Children(func() {
			if bitmap := a.ensureThumbnail(item); bitmap != nil {
				ui.Image(c, bitmap).Fill().Fit(ui.Contain).Radius(8)
			} else {
				svg, fg, _ := typeVisual(t, item.Type)
				ui.Column(c).Fill().Center().Gap(5).Children(func() {
					ui.Icon(c, svg).Size(34, 34).TextColor(fg).Opacity(0.75)
					ui.Text(c, item.Type.String()).FontSize(10).TextColor(t.TextFaint)
				})
			}
		})
		ui.Column(c).Gap(2).Padding(7, 2, 0, 2).Children(func() {
			name := ui.Text(c, item.Name).FontSize(12).FontWeight(600).SingleLine()
			name.Tooltip(item.Name)
			location := item.Path
			if location == "" {
				location = item.URI
			}
			loc := ui.Text(c, location).FontSize(10).TextColor(t.Theme.TextMuted).SingleLine()
			loc.Tooltip(location)
		})
		ui.Row(c).Padding(7, 2, 0, 2).Gap(4).Children(func() {
			ui.Text(c, item.Type.String()).FontSize(10).TextColor(t.TextFaint).Grow(1).SingleLine()
			statusChip(c, t, item.Status)
		})
	})
	card.PopoverMenu(func(m *ui.Menu) {
		a.resourceMenu(m, item)
	})
}

// resourceMenu is the one quick-action menu shared by list rows and grid
// cards. Its closures capture the clicked record, not the current detail.
func (a *App) resourceMenu(m *ui.Menu, item domain.Resource) {
	// The menu is built as it opens: bringing its record into the selection
	// here makes the inspector and the rows agree before any item runs.
	a.selectResource(item.ID)
	if a.ViewMode == ViewModeGrid {
		a.chosenGrid = a.indexChosenGrid()
	} else {
		a.chosenRow = a.indexChosen()
	}
	if m.Item("打开").Chosen() {
		a.openResource(item.ID)
	}
	if !item.Type.Link() && m.Item("定位").Chosen() {
		a.revealResource(item.ID)
	}
	m.Separator()
	if m.Item("编辑…").Chosen() {
		a.editResource(item)
	}
	m.Separator()
	if m.Item("刷新状态").Chosen() {
		a.refreshResource(item.ID)
	}
	if !item.Type.Link() && m.Item("重新定位…").Chosen() {
		a.relocateResource(item.ID, item.Type == domain.TypeFolder)
	}
	m.Separator()
	if m.Item("删除").Danger().Chosen() {
		a.removeResource(item.ID)
	}
}

func (a *App) indexChosenGrid() int {
	for i, item := range a.Items {
		if item.ID == a.Chosen {
			return i
		}
	}
	return -1
}
