package ui

import (
	"context"
	"runtime"
	"strings"
	"time"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// QuickSearch is the state of the independent search window. It reads the same
// service, and so the same library, as the main window: a save in either
// window is visible to the other, and opening a result here records the visit
// the main window's "最近访问" view shows.
type QuickSearch struct {
	Library *service.Library

	// Rev publishes a change to the plain fields below; the signals are the
	// field, the selection and the flags the widgets follow.
	Rev       *ui.Signal[uint64]
	Keyword   *ui.Signal[string]
	Chosen    *ui.Signal[string]
	Searching *ui.Signal[bool]
	Message   *ui.Signal[string]

	// Results holds the page the keyword was read for, newest first.
	Results []domain.Resource

	// Field is the search input, kept so Open can focus it.
	Field ui.Element

	// Publish, Live and Hide are injected by the app; OnOpened tells the main
	// window that a result was opened, so its list and notice stay current.
	// OpenResult performs the system request for a result; nil uses the
	// library's own Open, and a test injects a recorder instead of launching
	// an app.
	Publish    func(func())
	Live       func() bool
	Hide       func()
	OnOpened   func(id, message string)
	OpenResult func(ctx context.Context, id string) error

	// Context is the window's lifetime.
	Context context.Context

	seq         int
	cancel      context.CancelFunc
	typingAt    time.Time
	typingTimer func()
	now         func() time.Time
	after       func(time.Duration, func()) func()
	keywordSeen string
	// opening guards against a key that reaches both the field's submit and
	// the window's Enter shortcut: the result must open once.
	opening bool
}

// NewQuickSearch returns the state of the search window over library.
func NewQuickSearch(library *service.Library) *QuickSearch {
	q := &QuickSearch{Library: library}
	q.ensureSignals()
	return q
}

func (q *QuickSearch) ensureSignals() {
	if q.Rev != nil {
		return
	}
	q.Rev = ui.NewSignal[uint64](0)
	q.Keyword = ui.NewSignal("")
	q.Chosen = ui.NewSignal("")
	q.Searching = ui.NewSignal(false)
	q.Message = ui.NewSignal("")
}

func (q *QuickSearch) bump() { q.Rev.Update(func(n uint64) uint64 { return n + 1 }) }

func (q *QuickSearch) bound[T any](fn func() T) func() T {
	return func() T {
		q.Rev.Get()
		return fn()
	}
}

func (q *QuickSearch) context() context.Context {
	if q.Context != nil {
		return q.Context
	}
	return context.Background()
}

// Alive reports whether results may still be published.
func (q *QuickSearch) Alive() bool {
	if q.Context != nil && q.Context.Err() != nil {
		return false
	}
	return q.Live == nil || q.Live()
}

// Open focuses the field and, when the draft already holds a keyword, reads it
// again. Showing and focusing the window is the app's job, so neither window
// calls the other.
func (q *QuickSearch) Open() {
	q.ensureSignals()
	if q.Field.Valid() {
		q.Field.Focus()
	}
	q.Message.Set("")
	if strings.TrimSpace(q.Keyword.Peek()) != "" {
		q.startSearch()
	}
}

// startSearch reads the first results of the typed keyword. Only the newest
// search publishes; an older result is dropped, so a slow read cannot replace
// what the user typed afterwards.
func (q *QuickSearch) startSearch() {
	q.ensureSignals()
	if q.Library == nil || q.Publish == nil {
		return
	}
	keyword := strings.TrimSpace(q.Keyword.Peek())
	q.keywordSeen = keyword
	q.seq++
	seq := q.seq
	if q.cancel != nil {
		q.cancel()
	}
	if keyword == "" {
		q.Searching.Set(false)
		q.Results = nil
		q.Chosen.Set("")
		q.Message.Set("")
		q.bump()
		return
	}
	ctx, cancel := context.WithCancel(q.context())
	q.cancel = cancel
	q.Searching.Set(true)
	library, publish := q.Library, q.Publish
	go func() {
		page, err := library.Search(ctx, domain.Query{Keyword: keyword, Limit: 50})
		publish(func() {
			if !q.Alive() || seq != q.seq {
				return
			}
			q.Searching.Set(false)
			if err != nil {
				q.Message.Set("搜索失败：" + err.Error())
				q.bump()
				return
			}
			q.Message.Set("")
			q.Results = page.Resources
			q.keepChosen()
			q.bump()
		})
	}()
}

// keepChosen keeps the selection on a result that is still listed, and picks
// the first result otherwise, so Enter always has something to open.
func (q *QuickSearch) keepChosen() {
	chosen := q.Chosen.Peek()
	for _, resource := range q.Results {
		if resource.ID == chosen {
			return
		}
	}
	if len(q.Results) > 0 {
		q.Chosen.Set(q.Results[0].ID)
		return
	}
	q.Chosen.Set("")
}

// move chooses the next or previous result, clamped at both ends.
func (q *QuickSearch) move(delta int) {
	if len(q.Results) == 0 {
		return
	}
	index := -1
	chosen := q.Chosen.Peek()
	for i, resource := range q.Results {
		if resource.ID == chosen {
			index = i
			break
		}
	}
	if index < 0 {
		index = 0
	} else {
		index += delta
	}
	if index < 0 {
		index = 0
	}
	if index >= len(q.Results) {
		index = len(q.Results) - 1
	}
	q.Chosen.Set(q.Results[index].ID)
}

// activate opens the chosen result, records the visit and hides the window.
// The main window is told so its list and "最近访问" view stay current.
func (q *QuickSearch) activate() {
	q.ensureSignals()
	if q.Library == nil || q.Publish == nil || q.opening {
		return
	}
	id := q.Chosen.Peek()
	if id == "" && len(q.Results) > 0 {
		id = q.Results[0].ID
	}
	if id == "" {
		return
	}
	var name string
	for _, resource := range q.Results {
		if resource.ID == id {
			name = resource.Name
			break
		}
	}
	open := q.OpenResult
	if open == nil {
		if q.Library == nil {
			return
		}
		open = q.Library.Open
	}
	publish := q.Publish
	q.opening = true
	go func() {
		err := open(q.context(), id)
		publish(func() {
			if !q.Alive() {
				return
			}
			q.opening = false
			if err != nil {
				q.Message.Set("打开失败：" + err.Error())
				q.bump()
				return
			}
			message := "已打开"
			if name != "" {
				message += "：" + name
			}
			if q.OnOpened != nil {
				q.OnOpened(id, message)
			}
			if q.Hide != nil {
				q.Hide()
			}
		})
	}()
}

// View builds the search window. MyGo runs it once; the field and the results
// are signals and bindings, so typing repaints the list without rebuilding the
// form.
func (q *QuickSearch) View() {
	q.ensureSignals()
	c := ui.Current()
	installProductTheme(c)
	q.now, q.after = c.Now, c.After
	ui.Shortcut(0, ui.KeyEscape, func() {
		if q.Hide != nil {
			q.Hide()
		}
	})
	ui.Shortcut(0, ui.KeyDown, func() { q.move(1) })
	ui.Shortcut(0, ui.KeyUp, func() { q.move(-1) })
	ui.Shortcut(0, ui.KeyEnter, func() { q.activate() })
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		ui.Row().Style(s.Padding(20, 20, 10, 20), s.Gap(10), s.Align(s.Center)).Children(func() {
			brandMark()
			ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
				ui.Text("快速搜索").Style(s.FontSize(18), s.FontWeight(s.Semibold))
				ui.Text("搜索全部资源并直接打开；不影响主窗口的筛选与排序。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
			ui.Text(searchShortcutHint()).Style(s.FontSize(10), s.TextColor(palette.TextFaint))
		})
		ui.Row().Style(s.Padding(4, 20, 10, 20)).Children(func() {
			field := ui.SearchField(q.Keyword).
				Placeholder("搜索全部资源：名称、路径、网址或备注")
			field.Ref(&q.Field)
			field.OnSubmit(func() { q.activate() })
			// Escape in the field would otherwise only clear the text; in
			// this window it closes, as the footer says.
			field.OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEscape && k.Mods == 0 {
					if q.Hide != nil {
						q.Hide()
					}
					return true
				}
				return false
			})
			field.Label("快速搜索关键词")
			field.Style(s.Grow(1))
			field.AutoFocus()
			// The search starts once typing settles, as the main window's
			// field does; the pause is short enough to feel immediate and
			// keeps a query per letter out of the way.
			ui.Watch(func() string { return strings.TrimSpace(q.Keyword.Get()) }, func(current, prev string) {
				if current == prev {
					return
				}
				if q.typingTimer != nil {
					q.typingTimer()
				}
				q.typingTimer = q.after(queryPause, func() {
					q.typingTimer = nil
					if strings.TrimSpace(q.Keyword.Peek()) != q.keywordSeen {
						q.startSearch()
					}
				})
			})
		})
		ui.Show(q.bound(func() bool { return q.Message.Get() != "" }), func() {
			ui.Row().Style(s.Padding(0, 20, 8, 20), s.Gap(6)).Children(func() {
				ui.Icon(icon("alert-triangle")).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Warning))
				ui.Text(q.Message).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
		})
		ui.Box().Style(s.Grow(1), s.Padding(0, 12)).Children(func() {
			q.resultsView()
		})
		ui.Row().Style(
			s.Padding(8, 20, 14, 20), s.Gap(10),
			s.BorderColor(palette.Hairline), s.BorderWidth(1, 0, 0, 0),
		).Children(func() {
			ui.Text("↵ 打开所选").Style(s.FontSize(10), s.TextColor(palette.TextFaint))
			ui.Text("Esc 清空，再按关闭").Style(s.FontSize(10), s.TextColor(palette.TextFaint))
			ui.Show(q.bound(func() bool { return q.Searching.Get() }), func() {
				ui.Row().Style(s.Gap(6), s.Grow(1), s.Justify(s.End)).Children(func() {
					ui.Spinner()
					ui.Text("正在搜索…").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
				})
			})
		})
	})
}

func (q *QuickSearch) resultsView() {
	empty := q.bound(func() bool { return len(q.Results) == 0 && !q.Searching.Get() })
	ui.Show(empty, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
			ui.Icon(icon("search")).Style(s.Width(24), s.Height(24), s.TextColor(palette.TextFaint))
			ui.Text(q.bound(func() string {
				if strings.TrimSpace(q.Keyword.Get()) == "" {
					return "输入关键词，搜索全部资源"
				}
				if q.Message.Get() != "" {
					return "搜索没有结果"
				}
				return "没有匹配的资源"
			})).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
	})
	ui.Show(q.bound(func() bool { return len(q.Results) > 0 }), func() {
		list := ui.List(
			q.bound(func() []domain.Resource { return q.Results }),
			func(item domain.Resource) string { return item.ID },
			func(item domain.Resource, r ui.ListRow) { q.resultRow(item, r) },
		)
		list.Style(s.Grow(1), s.Gap(2)).
			RowHeight(48).
			RowLabel(func(item domain.Resource) string { return item.Name }).
			Label("搜索结果").
			Select(q.Chosen).
			OnActivate(func(item domain.Resource) { q.activateItem(item.ID) })
	})
}

func (q *QuickSearch) resultRow(item domain.Resource, r ui.ListRow) {
	ui.Row().Style(s.Padding(0, 10), s.Gap(10), s.Align(s.Center), s.Height(48)).Children(func() {
		typeTile(item.Type, 32)
		ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
			ui.Text(item.Name).Style(
				s.FontSize(13), s.FontWeight(s.Medium), s.NoWrap(true),
				s.TextColor(func() s.Color {
					if r.Selected() {
						return s.Palette.AccentText
					}
					return s.Palette.Text
				}),
			)
			location := item.Path
			if location == "" {
				location = item.URI
			}
			ui.Text(location).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
		})
		statusChip(item.Status)
	})
}

// activateItem opens one result directly, as a double click does.
func (q *QuickSearch) activateItem(id string) {
	if id != "" {
		q.Chosen.Set(id)
	}
	q.activate()
}

// searchShortcutHint names the search accelerator in the platform's idiom.
func searchShortcutHint() string {
	if runtime.GOOS == "darwin" {
		return "⌘⇧F"
	}
	return "Ctrl+Shift+F"
}
