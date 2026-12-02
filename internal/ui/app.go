// Package ui draws Larder's three-pane window: navigation, the resource
// list and the detail panel. It holds no rules: it asks the service, shows
// what comes back, and publishes results through Window.Update.
package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"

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

// App is the state the window shows. Its view builds the interface from it,
// on the main thread, whenever the window needs a frame.
type App struct {
	Library *service.Library

	Ready     bool
	LoadError error
	Notice    string
	// Busy is true while any write task is outstanding. The list and the
	// detail are read by separate tasks, so a flag would let the first one to
	// finish clear it while the other was still running; pending counts them.
	Busy    bool
	pending int

	// Query is the one condition set the list shows. The navigation, the
	// search field and the filter selectors are all inputs to it; none of
	// them keeps a second copy that could disagree.
	Query domain.Query
	// Keyword is what the search field edits, and appliedKeyword the text the
	// page shown was read for; a difference means a search is still pending.
	Keyword        string
	appliedKeyword string
	lastKeyword    string
	// shownKeyword is the keyword of the page on screen. It changes when the
	// page is published, not when the query starts, so the result summary
	// never claims a search the rows do not belong to.
	shownKeyword string

	// Items holds the current page, Chosen the identifier of the selected
	// record, and Next where a further page starts.
	Items []domain.Resource
	// More reports that the query has rows after the page shown.
	More       bool
	Chosen     string
	chosenRow  int // the row the list reports; -1 for none
	List       ui.ListState
	Grid       ui.GridState
	chosenGrid int // the item the grid reports; -1 for none
	ViewMode   ViewMode
	Next       *domain.Cursor
	// shownPage reports that a page has been published since the library
	// opened. Before it, an empty list means "nothing read yet"; after it, an
	// empty page means "no matches".
	shownPage bool

	// Searching is true while a query reads the library; it is separate from
	// Busy because a search must not refuse typing or the next keystroke.
	Searching bool
	// searchingSince is the frame time the running query was first drawn at,
	// set on that frame rather than where the query starts: a fetch may begin
	// from a click inside a frame, from a posted task, or during startup, and
	// all three need the same clock as the frames that follow.
	searchingSince time.Time
	// SearchError is why the last query failed, shown apart from the task
	// Notice so a write result is not overwritten by a later list reload.
	SearchError string

	// typingAt is when the keyword last changed.
	typingAt time.Time

	// seq orders searches: only the newest may publish its page. cancel stops
	// the query that is no longer wanted, so a slow search does not hold the
	// connection while a newer one waits.
	seq    int
	cancel context.CancelFunc

	// Collections is the tree shown in the navigation, Tags the tag list,
	// and Counts the global totals shown beside them.
	Collections []*service.CollectionNode
	Tags        []domain.Tag
	Counts      service.Counts
	Open        map[string]bool

	// InspectorOpen is the user's preference; the inspector still appears
	// only while a resource is selected. FilterOpen owns the filter popover.
	InspectorOpen bool
	FilterOpen    bool
	PrefsPath     string
	uiStateReady  bool
	SearchHandle  ui.Handle

	// Detail is the selected resource with its collections and tags, so the
	// right pane does not query per field.
	Detail            *domain.Resource
	DetailCollections []domain.Collection
	DetailTags        []domain.Tag

	// saved is what the running task saved, read when it completes so the
	// completion message can say whether a duplicate was reused.
	saved *service.SaveResult

	// Form state for the small dialogs.
	Editing              bool
	EditTarget           string
	EditName             string
	EditNote             string
	AddingURL            bool
	URLType              domain.Type
	URLDraft             string
	URLMessage           string
	EditingCollection    bool
	CollectionName       string
	CollectionParent     string
	RenamingCollection   bool
	CollectionTarget     string
	RenamingTag          bool
	TagName              string
	TagTarget            string
	AssigningCollections bool
	AssigningTags        bool
	// TagDraft is the tag assignment dialog's selection, and TagQuery the
	// text still being typed there. Keeping them apart lets a quick pick keep
	// a name with spaces whole, while an unfinished name is committed by Save
	// instead of being lost.
	TagDraft         []string
	TagQuery         string
	MovingCollection bool
	MoveTarget       string
	MoveParent       string
	MoveMessage      string

	// Data management: the dialog, the restore confirmation, and the message
	// the last maintenance task reported. Restoring bool keeps the alert the
	// only way into a restore, so a click that arrives twice cannot start two.
	ManagingData  bool
	Restoring     bool
	RestoreBackup string
	DataMessage   string
	Maintaining   string

	// Publish posts a function to the main thread; Live reports whether the
	// window still exists; Choose runs a file dialog for one local resource
	// type. They are injected so the window can run without a native window in
	// tests.
	Publish func(func())
	Live    func() bool
	Choose  func(kind domain.Type) (string, error)
	// ChooseBackup picks the backup file a restore reads, and ChooseSave picks
	// where a backup or an export is written. Both are injected for the same
	// reason as Choose.
	ChooseBackup func() (string, error)
	ChooseSave   func(suggested string) (string, error)

	// Quick is the quick-capture window's state and OpenQuick summons it.
	// The two windows share one library, so what either saves is what the
	// other reads; neither keeps a second copy of a record.
	Quick     *Quick
	OpenQuick func()

	// ShortcutError and TrayError report why the background entries are
	// missing, so a failure to register the key or show the icon is visible
	// rather than a feature that silently does nothing.
	ShortcutError error
	TrayError     error

	// Thumbs keeps decoded grid previews; LoadThumbnail is injected in tests
	// so a test need not write a real image.
	Thumbs        thumbnailCache
	LoadThumbnail func(path string) (*ui.Bitmap, error)

	// Context is the window's lifetime; work stops when it is cancelled.
	Context context.Context
}

// busyAdd records one more or one fewer outstanding task and keeps Busy in
// step with the count.
func (a *App) busyAdd(delta int) {
	a.pending += delta
	if a.pending < 0 {
		a.pending = 0
	}
	a.Busy = a.pending > 0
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

// noteSearchFrame starts the placeholder clock on the first frame a query is
// drawn at, and asks for the frame that shows the placeholder once the
// deadline passes: a slow read turns into one at the deadline rather than at
// whichever repaint happens next.
func (a *App) noteSearchFrame(c *ui.Context) {
	if !a.Searching {
		return
	}
	now := c.Now()
	if a.searchingSince.IsZero() {
		a.searchingSince = now
	}
	if wait := searchPlaceholderDelay - now.Sub(a.searchingSince); wait > 0 {
		c.After(wait)
	}
}

// searchSlow reports whether the running query has taken long enough to say
// it is loading. Until it has, the page already on screen stays.
func (a *App) searchSlow(now time.Time) bool {
	return a.Searching && !a.searchingSince.IsZero() && now.Sub(a.searchingSince) >= searchPlaceholderDelay
}

// View builds one frame.
func (a *App) View(c *ui.Context) {
	a.ensureUIState()
	t := applyProductTheme(c)
	if a.Open == nil {
		a.Open = map[string]bool{
			groupTypes:       true,
			groupCollections: true,
			groupTags:        true,
		}
	}
	ui.Column(c).Fill().Background(t.Theme.Background).Children(func() {
		switch {
		case a.LoadError != nil:
			a.errorPane(c, t)
			a.dialogs(c, t)
		case !a.Ready:
			ui.Column(c).Fill().Center().Gap(10).Children(func() {
				ui.Spinner(c)
				ui.Text(c, "正在打开收藏库…").TextColor(t.Theme.TextMuted)
			})
		default:
			ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
				a.sidebar(c, t)
				a.content(c, t)
				if a.Detail != nil && a.InspectorOpen {
					a.inspector(c, t)
				}
			})
			a.dialogs(c, t)
		}
	})
	a.noteSearchFrame(c)
}

func (a *App) errorPane(c *ui.Context, t themeTokens) {
	ui.Column(c).Fill().Center().Gap(10).Children(func() {
		ui.Icon(c, icon("alert-triangle")).Size(30, 30).TextColor(t.Theme.Danger)
		ui.Text(c, "无法打开收藏库").FontSize(18).FontWeight(600)
		ui.Text(c, a.LoadError.Error()).TextColor(t.Theme.TextMuted)
	})
}

func (a *App) activeKey() string {
	dimensions := 0
	key := ""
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
func filterSelect[T comparable](c *ui.Context, a *App, name string, choices []filterChoice[T], selected *T) {
	ui.Column(c).Gap(3).Children(func() {
		ui.Text(c, name).FontSize(10).FontWeight(600).TextColor(c.Theme().TextMuted)
		sel := ui.SelectBase(c, selected)
		t := c.Theme()
		// The trigger is a popup button for assistive technology, so it reads
		// the current choice as its value rather than only drawing it. The
		// visible caption above names the dimension; the control's own label
		// adds "筛选" so it stays distinct from the sidebar's section title.
		sel.Trigger.Label(name+"筛选").Value(choiceLabel(choices, *selected)).
			Padding(6, 10).Radius(8).Border(1, t.Border).
			Background(t.Background).Justify(ui.SpaceBetween).FillWidth().Children(func() {
			ui.Text(c, choiceLabel(choices, *selected)).SingleLine()
			ui.Text(c, "▾").TextColor(t.TextMuted).FontSize(12)
		})
		sel.Popup(func(panel ui.Element) {
			panel.Padding(4).Radius(10).Background(t.Background).Border(1, t.Border).Children(func() {
				for _, choice := range choices {
					item := sel.Item(choice.ID).Padding(6, 10).Radius(6)
					item.Label(name + "：" + choice.Label)
					if item.Highlighted() {
						item.Background(t.Accent).TextColor(t.AccentText)
					}
					item.Children(func() { ui.Text(c, choice.Label).SingleLine() })
				}
			})
		})
		// The change notice is read after the popup, because choosing an option
		// writes the selected value from there: reading it before would start the
		// query with the previous choice and show a page that filter does not
		// describe.
		if sel.Trigger.Changed() {
			a.queryEdited()
		}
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

func (a *App) typeChoices() []filterChoice[domain.Type] {
	choices := []filterChoice[domain.Type]{{Label: filterAll}}
	for _, typ := range []domain.Type{domain.TypeFile, domain.TypeFolder, domain.TypeURL, domain.TypeGitRepo, domain.TypeImage, domain.TypeVideo} {
		choices = append(choices, filterChoice[domain.Type]{ID: typ, Label: typ.String()})
	}
	return choices
}

// collectionChoices lists the collections, indented by path. Two collections
// may share a name, even under the same parent, because the library allows
// it; every duplicate path then gets a suffix so the list is unambiguous. The
// choice is the identifier, not the label.
func (a *App) collectionChoices() []filterChoice[string] {
	flat := flattenCollections(a.Collections, nil)
	base := make([]string, len(flat))
	reserved := map[string]bool{filterAll: true}
	counts := map[string]int{}
	for i, collection := range flat {
		base[i] = a.collectionPathLabel(collection)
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

// collectionPathLabel writes a collection as its path in the tree, because
// two collections may share a name under different parents.
func (a *App) collectionPathLabel(collection domain.Collection) string {
	names := []string{collection.Name}
	parent := collection.ParentID
	for depth := 0; parent != "" && depth < 64; depth++ {
		var found bool
		for _, candidate := range flattenCollections(a.Collections, nil) {
			if candidate.ID == parent {
				names = append([]string{candidate.Name}, names...)
				parent = candidate.ParentID
				found = true
				break
			}
		}
		if !found {
			break
		}
	}
	return strings.Join(names, " / ")
}

// scopeLabel names the filters the list shows, so an empty list can say why it
// is empty. The keyword and the result count are in resultSummary, which
// changes when a page is published rather than when a query starts.
func (a *App) scopeLabel() string {
	parts := make([]string, 0, 3)
	if a.Query.Type != "" {
		parts = append(parts, "类型："+a.Query.Type.String())
	}
	if a.Query.CollectionID != "" {
		parts = append(parts, "集合："+a.collectionName(a.Query.CollectionID))
	}
	if a.Query.TagID != "" {
		parts = append(parts, "标签： #"+a.tagName(a.Query.TagID))
	}
	if len(parts) == 0 {
		return "全部资源"
	}
	return strings.Join(parts, " · ")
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
func (a *App) hasFilters() bool {
	return strings.TrimSpace(a.Keyword) != "" || a.Query.Type != "" || a.Query.CollectionID != "" || a.Query.TagID != ""
}

// filteredPage reports whether the page shown was read for a condition. It
// uses the keyword of the published page and the query that produced it, not
// the text still being typed, so an empty library is not called a search
// before its result arrives.
func (a *App) filteredPage() bool {
	return a.shownKeyword != "" || a.Query.Type != "" || a.Query.CollectionID != "" || a.Query.TagID != ""
}

func (a *App) indexChosen() int {
	for i, item := range a.Items {
		if item.ID == a.Chosen {
			return i
		}
	}
	return -1
}

func (a *App) summary(item domain.Resource) string {
	return item.Type.String() + " · " + item.Status.String()
}
