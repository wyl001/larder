// Package ui draws Larder's three-pane window: navigation, the resource
// list and the detail panel. It holds no rules: it asks the service, shows
// what comes back, and publishes results through Window.Update.
//
// MyGo 1.0 draws a view once and follows signals after that. The values an
// element shows are therefore signals, or bindings over `Rev`, the revision
// of the plain model below them. Everything here is written on the main
// thread, as MyGo asks: a worker publishes through App.Post, which reaches
// this thread before it runs.
package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The navigation groups stay open by default.
const (
	groupTypes       = "group:types"
	groupCollections = "group:collections"
	groupTags        = "group:tags"
	// filterResultKey names the navigation state of a combination of filters;
	// it is not a filter identifier, so it cannot collide with one.
	filterResultKey = "filter:result"
)

// filterAll is the first entry of every filter selector: the dimension the
// selector controls is not narrowed.
const filterAll = "全部"

// queryPause is how long the window waits after the last keystroke before it
// searches. The wait is part of the approved 500 ms budget (requirement 11),
// so it must stay well below it: typing should not start a query per letter,
// and the pause must not eat the time the query itself needs.
const queryPause = 150 * time.Millisecond

// searchPlaceholderDelay is how long a query may run before the list says it
// is loading. A query against the local library answers in a few
// milliseconds, so a navigation click or a keystroke keeps the page on screen
// while the next one is read; only a read slow enough to be noticed swaps in
// the placeholder. Without the delay every switch between two empty views
// flashed three skeleton rows.
const searchPlaceholderDelay = 150 * time.Millisecond

// DefaultQuery is what the window shows when it opens.
func DefaultQuery() domain.Query { return domain.Query{} }

// Reload refreshes the list and the navigation, for the app to call once the
// library is open.
func (a *App) Reload() { a.reload() }

// SelectResource chooses a record in the main window, so another window that
// opened it can point the main list and inspector at the same record.
func (a *App) SelectResource(id string) { a.selectResource(id) }

// App is the state the window shows.
//
// The plain fields are the model: the page, the navigation, the record shown
// in the inspector. The signals are the inputs a widget owns and the flags
// the whole window reads; changing one is followed by whatever reads it.
// A change to a plain field is published by bumping Rev, and the bindings
// that show the model re-run. Keeping the widgets' own inputs (a field's
// draft, a list's choice, a dialog's open flag) in signals is what lets a
// publish redraw the page around them without touching what the user is
// typing in.
type App struct {
	Library *service.Library

	Ready     bool
	LoadError error

	// Rev orders the bindings that show the plain model. A binding reads it
	// before the fields it shows, so one bump makes them all show again.
	Rev *ui.Signal[uint64]

	// Busy is true while any write task is outstanding. The list and the
	// detail are read by separate tasks, so a flag would let the first one to
	// finish clear it while the other was still running; pending counts them.
	Busy    *ui.Signal[bool]
	pending int

	// Keyword is what the search field edits, and appliedKeyword the text the
	// page shown was read for; a difference means a search is still pending.
	// typingAt is when the keyword last changed, so a query starts only once
	// typing settled.
	Keyword        *ui.Signal[string]
	appliedKeyword string
	typingAt       time.Time
	// shownKeyword is the keyword of the page on screen. It changes when the
	// page is published, not when the query starts, so the result summary
	// never claims a search the rows do not belong to.
	shownKeyword string

	// Query is the one condition set the list shows. The navigation, the
	// search field and the filter selectors are all inputs to it; none of
	// them keeps a second copy that could disagree.
	Query domain.Query
	// navigationNeeded reports that the sidebar may describe an older
	// library: startup, a write task, a restore or an explicit reload. A
	// keyword or filter fetch carries the read too while it is set, so a
	// reload canceled by a quick click does not leave the sidebar stale; a
	// successful navigation publish clears it.
	navigationNeeded bool
	// The selectors bind these, and a watch copies them into Query: a select
	// writes its signal as the user chooses, and the query follows.
	typeFilter       *ui.Signal[string]
	collectionFilter *ui.Signal[string]
	tagFilter        *ui.Signal[string]

	// Items holds the current page, Chosen the identifier of the selected
	// record, and Next where a further page starts. The list and the grid
	// choose into Selected, which holds every chosen record for a batch
	// action; Chosen is the one the inspector shows.
	Items    []domain.Resource
	Chosen   *ui.Signal[string]
	Selected *ui.Set[string]
	// More reports that the query has rows after the page shown.
	More     bool
	ViewMode *ui.Signal[ViewMode]
	Next     *domain.Cursor
	// shownPage reports that a page has been published since the library
	// opened. Before it, an empty list means "nothing read yet"; after it, an
	// empty page means "no matches".
	shownPage bool

	// Searching is true while a query reads the library; it is separate from
	// Busy because a search must not refuse typing or the next keystroke.
	Searching *ui.Signal[bool]
	// searchingSince is the moment the running query was first drawn as
	// searching, set on that frame rather than where the query starts: a fetch
	// may begin from a click inside a frame, from a posted task, or during
	// startup, and all three need the same clock as the frames that follow.
	searchingSince time.Time
	// typingTimer cancels the query scheduled for the end of the typing pause.
	typingTimer func()
	// now and after are the window's clock and its timer, captured once as the
	// view is made: a fetch starts from a handler, from a posted task or from
	// startup, and all of them must read the same clock as the frames do.
	now   func() time.Time
	after func(time.Duration, func()) func()
	// thumbs keeps one revision signal per record whose preview a grid cell
	// follows. A decoded preview bumps only its record's signal, so one image
	// landing redraws its cell instead of republishing the whole list.
	thumbs map[string]*ui.Signal[uint64]
	// SearchError is why the last query failed, shown apart from the task
	// Notice so a write result is not overwritten by a later list reload.
	SearchError *ui.Signal[string]

	// seq orders searches: only the newest may publish its page. cancel stops
	// the query that is no longer wanted, so a slow search does not hold the
	// connection while a newer one waits.
	seq    int
	cancel context.CancelFunc

	// Collections is the tree shown in the navigation, Tags the tag list,
	// and Counts the global totals shown beside them. Open holds the
	// navigation sections the user left open, by key, and its signals are
	// what the rows follow.
	Collections []*service.CollectionNode
	Tags        []domain.Tag
	Counts      service.Counts
	open        map[string]*ui.Signal[bool]

	// InspectorOpen and FilterOpen are the user's preferences; the inspector
	// still appears only while a resource is selected.
	InspectorOpen *ui.Signal[bool]
	FilterOpen    *ui.Signal[bool]
	PrefsPath     string
	uiStateReady  bool
	// Search is the search field, kept so a shortcut can focus it.
	Search ui.Element

	// Detail is the selected resource with its collections and tags, so the
	// right pane does not query per field. detailFor is the identifier that
	// detail was read for, so a late result for another record is dropped.
	detailFor         string
	Detail            *domain.Resource
	DetailCollections []domain.Collection
	DetailTags        []domain.Tag

	// saved is what the running task saved, read when it completes so the
	// completion message can say whether a duplicate was reused.
	saved *service.SaveResult
	// dropped is the drop notice the running task prepared, read when the
	// task completes, since the generic completion would lose the count.
	dropped string

	// Form state for the small dialogs. Each draft and open flag is a signal,
	// so a dialog keeps its caret and its focus while the page behind it is
	// published.
	Editing              *ui.Signal[bool]
	EditTarget           string
	EditName             *ui.Signal[string]
	EditNote             *ui.Signal[string]
	AddingURL            *ui.Signal[bool]
	URLType              domain.Type
	URLDraft             *ui.Signal[string]
	URLMessage           *ui.Signal[string]
	EditingCollection    *ui.Signal[bool]
	CollectionName       *ui.Signal[string]
	CollectionParent     string
	RenamingCollection   bool
	CollectionTarget     string
	RenamingTag          *ui.Signal[bool]
	TagName              *ui.Signal[string]
	TagTarget            string
	AssigningCollections *ui.Signal[bool]
	AssigningTags        *ui.Signal[bool]
	// Batch dialogs add tags or collections to every selected record. They
	// share the tag draft and query with the single-record tag dialog: only
	// one of the two is open at a time.
	BatchAssigningTags        *ui.Signal[bool]
	BatchAssigningCollections *ui.Signal[bool]
	BatchCollectionDraft      *ui.Signal[[]string]
	// TagDraft is the tag assignment dialog's selection, and TagQuery the
	// text still being typed there. Keeping them apart lets a quick pick keep
	// a name with spaces whole, while an unfinished name is committed by Save
	// instead of being lost.
	TagDraft         *ui.Signal[[]string]
	TagQuery         *ui.Signal[string]
	MovingCollection *ui.Signal[bool]
	MoveTarget       string
	MoveParent       string
	MoveMessage      *ui.Signal[string]

	// Data management: the dialog, the restore confirmation, and the message
	// the last maintenance task reported. Restoring keeps the alert the only
	// way into a restore, so a click that arrives twice cannot start two.
	ManagingData  *ui.Signal[bool]
	Restoring     *ui.Signal[bool]
	RestoreBackup string
	DataMessage   *ui.Signal[string]
	Maintaining   *ui.Signal[string]

	// The recycle bin asks before anything leaves the library for good:
	// Purging is the confirmation for one record, EmptyingTrash for all of
	// them. A plain delete only moves a record to the bin.
	Purging       *ui.Signal[bool]
	PurgeTarget   string
	PurgeName     string
	EmptyingTrash *ui.Signal[bool]

	// Notice is the outcome of the last task, shown under the search bar.
	Notice *ui.Signal[string]

	// Publish posts a function to the main thread; Live reports whether the
	// window still exists; Choose runs a file dialog for one local resource
	// type. They are injected so the window can run without a native window in
	// tests.
	Publish func(func())
	Live    func() bool
	Choose  func(kind domain.Type) (string, error)
	// ChooseBackup picks the backup file a restore reads, and ChooseSave picks
	// where a backup or an export is written. ChooseImport picks the file an
	// import reads. All are injected for the same reason as Choose.
	ChooseBackup func() (string, error)
	ChooseSave   func(suggested string) (string, error)
	ChooseImport func(kind string) (string, error)

	// Quick is the quick-capture window's state and OpenQuick summons it.
	// QuickSearch is the independent search window and OpenSearch summons it.
	// The windows share one library, so what either saves is what the others
	// read; none keeps a second copy of a record.
	Quick       *Quick
	OpenQuick   func()
	QuickSearch *QuickSearch
	OpenSearch  func()

	// ShortcutError, SearchShortcutError and TrayError report why the
	// background entries are missing, so a failure to register a key or show
	// the icon is visible rather than a feature that silently does nothing.
	// They are signals because the app registers them after the window is
	// made.
	ShortcutError       *ui.Signal[error]
	SearchShortcutError *ui.Signal[error]
	TrayError           *ui.Signal[error]

	// Thumbs keeps decoded grid previews; LoadThumbnail is injected in tests
	// so a test need not write a real image. Icons does the same for the
	// page icon of a website, fetched from its address when the inspector
	// shows it.
	Thumbs        thumbnailCache
	LoadThumbnail func(path string) (*ui.Bitmap, error)
	Icons         pageIcons
	LoadIcon      func(url string) (*ui.Bitmap, error)

	// Context is the window's lifetime; work stops when it is cancelled.
	Context context.Context
}

// ensureSignals makes the signals the view binds to, once. A test may build
// an App by hand, so every entry point calls this before it reads them.
func (a *App) ensureSignals() {
	if a.Rev != nil {
		return
	}
	a.Rev = ui.NewSignal[uint64](0)
	a.Busy = ui.NewSignal(false)
	a.Keyword = ui.NewSignal("")
	a.Chosen = ui.NewSignal("")
	a.Selected = ui.NewSet[string]()
	a.ViewMode = ui.NewSignal(ViewModeList)
	a.Searching = ui.NewSignal(false)
	a.SearchError = ui.NewSignal("")
	a.Notice = ui.NewSignal("")
	a.InspectorOpen = ui.NewSignal(true)
	a.FilterOpen = ui.NewSignal(false)
	a.Editing = ui.NewSignal(false)
	a.EditName = ui.NewSignal("")
	a.EditNote = ui.NewSignal("")
	a.AddingURL = ui.NewSignal(false)
	a.URLDraft = ui.NewSignal("")
	a.URLMessage = ui.NewSignal("")
	a.EditingCollection = ui.NewSignal(false)
	a.CollectionName = ui.NewSignal("")
	a.RenamingTag = ui.NewSignal(false)
	a.TagName = ui.NewSignal("")
	a.AssigningCollections = ui.NewSignal(false)
	a.AssigningTags = ui.NewSignal(false)
	a.BatchAssigningTags = ui.NewSignal(false)
	a.BatchAssigningCollections = ui.NewSignal(false)
	a.BatchCollectionDraft = ui.NewSignalFunc([]string(nil), nil)
	a.TagDraft = ui.NewSignalFunc([]string(nil), nil)
	a.TagQuery = ui.NewSignal("")
	a.MovingCollection = ui.NewSignal(false)
	a.MoveMessage = ui.NewSignal("")
	a.ManagingData = ui.NewSignal(false)
	a.Restoring = ui.NewSignal(false)
	a.DataMessage = ui.NewSignal("")
	a.Maintaining = ui.NewSignal("")
	a.Purging = ui.NewSignal(false)
	a.EmptyingTrash = ui.NewSignal(false)
	a.ShortcutError = ui.NewSignalFunc[error](nil, nil)
	a.SearchShortcutError = ui.NewSignalFunc[error](nil, nil)
	a.TrayError = ui.NewSignalFunc[error](nil, nil)
	a.open = map[string]*ui.Signal[bool]{}
	// The first fetch shows the sidebar, which has never been read.
	a.navigationNeeded = true
}

// bump publishes a change to the plain model.
func (a *App) bump() { a.Rev.Update(func(n uint64) uint64 { return n + 1 }) }

// bound is a binding over the plain model: it reads the revision and then
// what fn gives, so a publish makes the element showing it run again. It is
// the one shape every binding that shows the model uses, which keeps a
// forgotten read from freezing a part of the window.
func (a *App) bound[T any](fn func() T) func() T {
	return func() T {
		a.Rev.Get()
		return fn()
	}
}

// tracked turns a slice of the plain model into what For, List or GridView
// follows.
func tracked[T any](a *App, fn func() []T) func() []T {
	return func() []T {
		a.Rev.Get()
		return fn()
	}
}

// openSignal is the state of one navigation section or collection, made the
// first time the row shows. Groups start open, a collection starts closed.
func (a *App) openSignal(key string) *ui.Signal[bool] {
	if a.open == nil {
		a.ShortcutError = ui.NewSignalFunc[error](nil, nil)
		a.SearchShortcutError = ui.NewSignalFunc[error](nil, nil)
		a.TrayError = ui.NewSignalFunc[error](nil, nil)
		a.open = map[string]*ui.Signal[bool]{}
	}
	if sig, ok := a.open[key]; ok {
		return sig
	}
	initial := key == groupTypes || key == groupCollections || key == groupTags
	sig := ui.NewSignal(initial)
	a.open[key] = sig
	return sig
}

// isOpen reports a section's state without following it, for handlers and
// tests.
func (a *App) isOpen(key string) bool {
	if a.open != nil {
		if sig, ok := a.open[key]; ok {
			return sig.Peek()
		}
	}
	return key == groupTypes || key == groupCollections || key == groupTags
}

// setOpen opens or closes a section, for handlers and tests.
func (a *App) setOpen(key string, open bool) { a.openSignal(key).Set(open) }

// busyAdd records one more or one fewer outstanding task and keeps Busy in
// step with the count.
func (a *App) busyAdd(delta int) {
	a.pending += delta
	if a.pending < 0 {
		a.pending = 0
	}
	a.Busy.Set(a.pending > 0)
}

// Post runs fn on the main thread, or not at all when the window is gone.
func (a *App) Post(fn func()) {
	if a.Publish == nil {
		return
	}
	a.Publish(fn)
}

// Alive reports whether results may still be published.
func (a *App) Alive() bool {
	if a.Context != nil && a.Context.Err() != nil {
		return false
	}
	return a.Live == nil || a.Live()
}

// View builds the window. MyGo runs it once; everything that changes after
// that is a binding, a Show, a For or a Dynamic over the signals below.
func (a *App) View() {
	a.ensureSignals()
	c := ui.Current()
	installProductTheme(c)
	a.ensureUIState()
	// The window's clock and its timer, taken once: a query may start from a
	// handler, a posted task or startup, and every one of them reads the same
	// clock as the frames that follow.
	a.now, a.after = c.Now, c.After
	ui.Column().Style(
		s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background),
	).Children(func() {
		ui.Show(a.bound(func() bool { return a.LoadError != nil }), func() {
			a.errorPane()
		})
		ui.Show(a.bound(func() bool { return a.LoadError == nil && !a.Ready }), func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
				ui.Spinner()
				ui.Text("正在打开收藏库…").Style(s.TextColor(s.Palette.TextMuted))
			})
		})
		ui.Show(a.bound(func() bool { return a.LoadError == nil && a.Ready }), func() {
			// Dropping files or folders from the system anywhere on the
			// window saves them as references. The drop target is the whole
			// window rather than the list, so it works in either view and
			// over the sidebar too.
			ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).OnFileDrop(func(files []string) {
				a.dropLocal(files)
			}).Children(func() {
				a.sidebar()
				a.content()
				a.inspector()
			})
		})
		a.dialogs()
	})
}

func (a *App) errorPane() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
		ui.Icon(icon("alert-triangle")).Style(s.Width(30), s.Height(30), s.TextColor(s.Palette.Danger))
		ui.Text("无法打开收藏库").Style(s.FontSize(18), s.FontWeight(s.Semibold))
		ui.Text(a.bound(func() string { return a.LoadError.Error() })).Style(s.TextColor(s.Palette.TextMuted))
	})
}

func (a *App) activeKey() string {
	dimensions := 0
	key := ""
	if a.Query.Scope != "" {
		dimensions++
		key = "scope:" + string(a.Query.Scope)
	}
	if a.Query.Type != "" {
		dimensions++
		key = "type:" + string(a.Query.Type)
	}
	if a.Query.CollectionID != "" {
		dimensions++
		key = "collection:" + a.Query.CollectionID
	}
	if a.Query.TagID != "" {
		dimensions++
		key = "tag:" + a.Query.TagID
	}
	if dimensions > 1 {
		return filterResultKey
	}
	return key
}

// filterChoice is one entry of a filter selector: the label the user sees and
// the identifier the query keeps. The selector binds the identifier, so a
// renamed collection or tag, or two entries sharing a name, cannot send the
// filter somewhere else.
type filterChoice[T comparable] struct {
	ID    T
	Label string
}

// filterSelect draws one filter. It uses the visible select base with the
// theme's look, because it chooses an identifier rather than the displayed
// string: the trigger shows the label for the chosen identifier.
func (a *App) filterSelect(name, dimension string, choices []filterChoice[string], selected *ui.Signal[string]) {
	ui.Column().Style(s.Gap(3)).Children(func() {
		ui.Text(name).Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
		sel := ui.SelectBase(selected)
		// The trigger is a popup button for assistive technology, so it reads
		// the current choice as its value rather than only drawing it. The
		// visible caption above names the dimension; the control's own label
		// adds "筛选" so it stays distinct from the sidebar's section title.
		trigger := sel.Trigger.Label(name + "筛选")
		trigger.Style(
			s.Padding(6, 10), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Background(s.Palette.Background), s.Justify(s.SpaceBetween), s.Width(s.Fill),
		)
		trigger.Children(func() {
			ui.Text(func() string { return choiceLabel(choices, selected.Get()) }).Style(s.NoWrap(true))
			ui.Text("▾").Style(s.TextColor(s.Palette.TextMuted), s.FontSize(12))
		})
		sel.Popup(func(panel ui.Element) {
			panel.Style(s.Padding(4), s.Radius(10), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
			panel.Children(func() {
				for _, choice := range choices {
					item := sel.Item(choice.ID)
					item.Label(name + "：" + choice.Label)
					item.Style(
						s.Padding(6, 10), s.Radius(6),
						s.Checked(s.Background(s.Palette.Accent)),
						s.Checked(s.TextColor(s.Palette.AccentText)),
					)
					item.Children(func() { ui.Text(choice.Label).Style(s.NoWrap(true)) })
				}
			})
		})
		// The choice reaches the query from a watch: the popup writes the
		// signal after the trigger is built, so reading it while building
		// would send the previous choice to the query and show a page that
		// filter does not describe.
		ui.Watch(func() string { return selected.Get() }, func(v, prev string) {
			if v != prev {
				a.applyFilter(dimension, v)
			}
		})
	})
}

// choiceLabel is the text shown for an identifier, the neutral one when it is
// the zero value or no longer exists (a collection deleted meanwhile).
func choiceLabel[T comparable](choices []filterChoice[T], id T) string {
	for _, choice := range choices {
		if choice.ID == id {
			return choice.Label
		}
	}
	var zero T
	if id == zero {
		return filterAll
	}
	return "已不存在"
}

func (a *App) typeChoices() []filterChoice[string] {
	choices := []filterChoice[string]{{Label: filterAll}}
	for _, typ := range []domain.Type{domain.TypeFile, domain.TypeFolder, domain.TypeURL, domain.TypeGitRepo, domain.TypeImage, domain.TypeVideo} {
		choices = append(choices, filterChoice[string]{ID: string(typ), Label: typ.String()})
	}
	return choices
}

// collectionChoices lists the collections, indented by path. Two collections
// may share a name, even under the same parent, because the library allows
// it; every duplicate path then gets a suffix so the list is unambiguous. The
// choice is the identifier, not the label.
func (a *App) collectionChoices() []filterChoice[string] {
	flat := flattenCollections(a.Collections, nil)
	// One index of the tree serves every path below: walking a collection's
	// parents must not flatten the whole tree once per level.
	byID := make(map[string]domain.Collection, len(flat))
	for _, collection := range flat {
		byID[collection.ID] = collection
	}
	base := make([]string, len(flat))
	reserved := map[string]bool{filterAll: true}
	counts := map[string]int{}
	for i, collection := range flat {
		base[i] = collectionPath(collection, byID)
		counts[base[i]]++
		reserved[base[i]] = true
	}
	seen := map[string]int{}
	choices := make([]filterChoice[string], 0, len(flat)+1)
	choices = append(choices, filterChoice[string]{Label: filterAll})
	for i, collection := range flat {
		label := base[i]
		if counts[label] > 1 {
			seen[label]++
			label = fmt.Sprintf("%s · %d", base[i], seen[label])
			// A real name may equal the suffixed form; extend the suffix
			// until it names nothing else.
			for reserved[label] {
				seen[base[i]]++
				label = fmt.Sprintf("%s · %d", base[i], seen[base[i]])
			}
			reserved[label] = true
		}
		choices = append(choices, filterChoice[string]{ID: collection.ID, Label: label})
	}
	return choices
}

func (a *App) tagChoices() []filterChoice[string] {
	choices := []filterChoice[string]{{Label: filterAll}}
	for _, tag := range a.Tags {
		choices = append(choices, filterChoice[string]{ID: tag.ID, Label: tag.Name})
	}
	return choices
}

// collectionPath writes a collection as its path in the tree, because two
// collections may share a name under different parents. byID is the tree
// indexed once by collectionChoices; a missing parent and a stored cycle both
// end the walk rather than loop, as the depth cap does.
func collectionPath(collection domain.Collection, byID map[string]domain.Collection) string {
	names := []string{collection.Name}
	seen := map[string]bool{collection.ID: true}
	parent := collection.ParentID
	for depth := 0; parent != "" && depth < 64; depth++ {
		ancestor, ok := byID[parent]
		if !ok || seen[parent] {
			break
		}
		names = append(names, ancestor.Name)
		seen[parent] = true
		parent = ancestor.ParentID
	}
	slices.Reverse(names)
	return strings.Join(names, " / ")
}

// resultSummary says how many rows the page holds, and to which keyword they
// belong, so an empty list can be told apart from a search that has not shown
// its results yet.
func (a *App) resultSummary() string {
	summary := fmt.Sprintf("显示 %d 条", len(a.Items))
	if a.More {
		summary += "，还有更多"
	}
	if a.shownKeyword != "" {
		return "搜索「" + a.shownKeyword + "」：" + summary
	}
	return summary
}

// tagName names a tag by identifier, for the filter summary.
func (a *App) tagName(id string) string {
	for _, tag := range a.Tags {
		if tag.ID == id {
			return tag.Name
		}
	}
	return "该标签"
}

// hasFilters reports whether the query or the text being typed would narrow
// the list; the button that clears it is shown while any of them is set.
// It follows the keyword, so the button appears as the user types. A scope is
// a navigation view rather than a filter, so it is not counted here; it is
// cleared by the same button, which is why hasFilters includes it.
func (a *App) hasFilters() bool {
	return strings.TrimSpace(a.Keyword.Get()) != "" || a.Query.Type != "" || a.Query.CollectionID != "" || a.Query.TagID != "" || a.Query.Scope != ""
}

// filteredPage reports whether the page shown was read for a condition. It
// uses the keyword of the published page and the query that produced it, not
// the text still being typed, so an empty library is not called a search
// before its result arrives.
func (a *App) filteredPage() bool {
	return a.shownKeyword != "" || a.Query.Type != "" || a.Query.CollectionID != "" || a.Query.TagID != "" || a.Query.Scope != ""
}

// searchSlow reports whether the running query has taken long enough to say
// it is loading. Until it has, the page already on screen stays.
func (a *App) searchSlow() bool {
	return a.Searching.Peek() && !a.searchingSince.IsZero() && a.now().Sub(a.searchingSince) >= searchPlaceholderDelay
}
