package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"

	"github.com/egoist/mygo/ui"
)

// Task is one background job. The window runs one at a time so dialogs,
// navigation and the list never race for the same record; a request while
// busy is refused, and the caller keeps the user's input rather than losing
// it.
type Task struct {
	Label string
	Run   func(ctx context.Context) error
	// After runs on the main thread once Run returned, before the list is
	// reloaded: it carries what the task learned, such as a save result. It
	// runs only when the task succeeded.
	After func()
	// Finally runs on the main thread after either outcome, before the list
	// is reloaded. It is where a task puts the window back into its resting
	// state even when the work failed, such as clearing a "working…" label.
	Finally func()
}

// start runs one task. It reports whether it started, so a caller keeps the
// user's input instead of closing over a refused save.
func (a *App) start(task Task) bool {
	a.ensureSignals()
	if a.Busy.Peek() {
		// The window runs one task at a time. Saying so is better than
		// dropping the request silently; a dialog keeps the user's input.
		a.Notice.Set("正在处理上一项操作，请稍候再试")
		return false
	}
	if a.Publish == nil || a.Library == nil {
		return false
	}
	a.busyAdd(1)
	a.Notice.Set("")
	ctx := a.Context
	go func() {
		err := task.Run(ctx)
		a.Post(func() {
			if !a.Alive() {
				return
			}
			a.busyAdd(-1)
			saved := a.saved
			a.saved = nil
			dropped := a.dropped
			a.dropped = ""
			switch {
			case err != nil:
				a.Notice.Set(task.Label + "失败：" + err.Error())
			case dropped != "":
				a.Notice.Set(dropped)
			case saved != nil && !saved.Created:
				a.Notice.Set(task.Label + "完成 · 已收藏（复用原记录）：" + saved.Resource.Name)
				a.selectResource(saved.Resource.ID)
			case saved != nil:
				a.Notice.Set(task.Label + "完成 · 已添加：" + saved.Resource.Name)
				a.selectResource(saved.Resource.ID)
			default:
				a.Notice.Set(task.Label + "完成")
			}
			if err == nil && task.After != nil {
				task.After()
			}
			if task.Finally != nil {
				task.Finally()
			}
			// Every completed task may have changed the record the detail
			// shows (an edit, a relocate, a collection change) and the rows
			// the query matches, so both panes are read again rather than
			// assuming which one is stale. The reload owns the search state
			// from here, so a click that arrives just after the task finished
			// waits for it instead of being dropped by a second request.
			a.reloadDetail()
			a.reload()
			a.bump()
		})
	}()
	return true
}

// keywordPending reports whether the typed keyword has not been searched yet.
func (a *App) keywordPending() bool {
	if a.Library == nil || a.Publish == nil {
		return false
	}
	return strings.ToLower(strings.TrimSpace(a.Keyword.Peek())) != strings.ToLower(a.appliedKeyword)
}

// startSearch applies the typed keyword and reads the first page.
func (a *App) startSearch() {
	a.appliedKeyword = strings.TrimSpace(a.Keyword.Peek())
	a.Query.Keyword = a.appliedKeyword
	a.Query.After = nil
	a.reloadList()
}

// queryEdited reads the first page of the changed query: a selector or a
// navigation click is a deliberate choice, so it needs no typing pause.
func (a *App) queryEdited() {
	a.Query.After = nil
	a.reloadList()
}

// filterValue reads one dimension of the query.
func (a *App) filterValue(dimension string) string {
	switch dimension {
	case "type":
		return string(a.Query.Type)
	case "collection":
		return a.Query.CollectionID
	case "tag":
		return a.Query.TagID
	}
	return ""
}

// applyFilter writes one dimension the user chose in a selector, and reads the
// list again. A dimension the query already holds is left alone: the selector
// is also written from the query when the navigation changes it, and that
// copy must not start a second query for the same page.
func (a *App) applyFilter(dimension, id string) {
	if a.filterValue(dimension) == id {
		return
	}
	switch dimension {
	case "type":
		a.Query.Type = domain.Type(id)
	case "collection":
		a.Query.CollectionID = id
	case "tag":
		a.Query.TagID = id
	}
	a.queryEdited()
}

// syncFilter writes a selector's signal without asking for a query: used when
// the query already changed and the control only has to show the new value.
func (a *App) syncFilter(sig *ui.Signal[string], v string) {
	if sig != nil && sig.Peek() != v {
		sig.Set(v)
	}
}

// chooseType, chooseCollection and chooseTag are the navigation presets: each
// narrows the query to one dimension, clears the other navigation choices and
// keeps the keyword the user typed. Filters chosen in the popover can still be
// combined with the resulting view.
func (a *App) chooseType(t domain.Type) {
	a.Query.Type, a.Query.CollectionID, a.Query.TagID, a.Query.Scope = t, "", "", ""
	a.syncFilters()
	a.queryEdited()
}

func (a *App) chooseCollection(collection domain.Collection) {
	a.Query.Type, a.Query.TagID, a.Query.Scope = "", "", ""
	a.Query.CollectionID = collection.ID
	a.syncFilters()
	a.queryEdited()
}

func (a *App) chooseTag(tag domain.Tag) {
	a.Query.Type, a.Query.CollectionID, a.Query.Scope = "", "", ""
	a.Query.TagID = tag.ID
	a.syncFilters()
	a.queryEdited()
}

// chooseScope is the common-view preset. It replaces the type, collection and
// tag navigation choices, and the two dated views also choose the order that
// makes their name true: recent visits by last access, recent saves by the
// saved time.
func (a *App) chooseScope(scope domain.Scope) {
	a.Query.Scope = scope
	a.Query.Type, a.Query.CollectionID, a.Query.TagID = "", "", ""
	switch scope {
	case domain.ScopeRecentOpened:
		a.Query.Sort = domain.SortOpened
	case domain.ScopeRecentAdded:
		a.Query.Sort = domain.SortAdded
	}
	a.syncFilters()
	a.queryEdited()
}

// chooseSort sets the list order and reads the first page again.
func (a *App) chooseSort(sort domain.Sort) {
	if a.Query.Sort == sort {
		return
	}
	a.Query.Sort = sort
	a.queryEdited()
}

// sortLabel names the current order in the toolbar.
func (a *App) sortLabel() string {
	switch a.Query.Sort {
	case domain.SortOpened:
		return "最近访问"
	case domain.SortName:
		return "名称"
	default:
		return "添加时间"
	}
}

// chooseNothing clears every filter, the scope and the keyword, back to the
// whole library in its natural order.
func (a *App) chooseNothing() {
	a.Query = domain.Query{}
	a.Keyword.Set("")
	a.appliedKeyword = ""
	a.syncFilters()
	a.queryEdited()
}

// syncFilters copies the query into the selectors, so a choice made in the
// navigation shows in the filter popover too.
func (a *App) syncFilters() {
	a.syncFilter(a.typeFilter, string(a.Query.Type))
	a.syncFilter(a.collectionFilter, a.Query.CollectionID)
	a.syncFilter(a.tagFilter, a.Query.TagID)
}

// clearFilter removes one navigation dimension while keeping the keyword and
// the other dimensions.
func (a *App) clearFilter(dimension string) {
	switch dimension {
	case "type":
		a.Query.Type = ""
		a.syncFilter(a.typeFilter, "")
	case "collection":
		a.Query.CollectionID = ""
		a.syncFilter(a.collectionFilter, "")
	case "tag":
		a.Query.TagID = ""
		a.syncFilter(a.tagFilter, "")
	default:
		return
	}
	a.queryEdited()
}

// clearSearchKeyword clears the field and its applied query immediately; the
// normal typing pause is for typing, not for pressing the chip's remove.
func (a *App) clearSearchKeyword() {
	a.Keyword.Set("")
	a.appliedKeyword = ""
	a.Query.Keyword = ""
	a.queryEdited()
}

// loadMore appends the next page of the same query. It keeps the rows already
// shown, so the user can continue reading while the next page loads.
func (a *App) loadMore() {
	if a.Next == nil || a.Searching.Peek() {
		// The button is disabled while a query runs; refusing here too keeps
		// a direct caller from asking for the same page twice.
		return
	}
	a.fetch(true, false)
}

// reload reads the first page of the current query and the navigation lists.
// It is for the moments the navigation itself may have changed: the library
// opened, a write task finished, a restore replaced the library, or the user
// asked to reload. The two reads share one task so the list and the sidebar
// are published together.
func (a *App) reload() {
	a.navigationNeeded = true
	// The tree a task just changed is the one the quick window's picker
	// shows; having it read it again only on the next summon keeps the two
	// windows in step without a read per keystroke.
	if a.Quick != nil {
		a.Quick.InvalidateChoices()
	}
	a.fetch(false, true)
}

// reloadList reads the first page of the current query without forcing the
// navigation read. A keyword or a filter narrows the list, not the global
// navigation counts, so a search does not pay for four count queries and the
// collection tree; a sidebar that is still stale from an unfinished reload is
// caught up anyway by fetch.
func (a *App) reloadList() { a.fetch(false, false) }

// fetch reads the library for the query, starting at its first page or after
// the last one shown. withNavigation adds the navigation read, for a fetch
// that may see a changed library. Only the newest fetch publishes; an older
// one whose result arrives late is discarded, so an old page cannot replace a
// newer query or append rows the user no longer asked for.
func (a *App) fetch(loadMore, withNavigation bool) {
	a.ensureSignals()
	if a.Library == nil || a.Publish == nil {
		return
	}
	a.seq++
	seq := a.seq
	if a.cancel != nil {
		a.cancel()
	}
	ctx := a.Context
	if ctx == nil {
		ctx = context.Background()
	}
	workCtx, cancel := context.WithCancel(ctx)
	a.cancel = cancel
	a.Searching.Set(true)
	// The placeholder clock starts now, on the window's clock, and the frame
	// that shows it is asked for once the deadline passes: a slow read turns
	// into a placeholder at the deadline rather than at whichever repaint
	// happens next.
	a.searchingSince = a.now()
	if a.after != nil {
		a.after(searchPlaceholderDelay, func() {
			if a.Searching.Peek() {
				a.bump()
			}
		})
	}
	library := a.Library
	query := a.Query
	// The navigation is read whenever the sidebar may be stale, not only when
	// the caller asked for a full reload: a click can cancel a reload that
	// had not published yet, and the sidebar must still catch up. A further
	// page never carries it: the rows it appends do not change the sidebar,
	// and the next first-page read would pay for it anyway.
	navigation := !loadMore && (withNavigation || a.navigationNeeded)
	if loadMore {
		query.After = a.Next
	} else {
		query.After = nil
	}
	go func() {
		// The two reads share one Access callback: the list and the sidebar
		// describe one library moment, and a reload holds the gate once.
		page, navigationData, err := library.SearchWithNavigation(workCtx, query, navigation)
		a.Post(func() {
			if !a.Alive() || seq != a.seq {
				// A newer fetch owns the list now; this result describes an
				// older query.
				return
			}
			a.Searching.Set(false)
			a.searchingSince = time.Time{}
			if err != nil {
				// A search failure is kept apart from the task notices: the
				// reload that follows every write task must not wipe the
				// message that says a write failed.
				if loadMore {
					// The rows already shown stay: a failed next page must
					// not empty the list the user is reading.
					a.SearchError.Set("加载更多失败：" + err.Error())
					a.bump()
					return
				}
				// The rows still shown belong to the previous query, so its
				// cursor cannot continue them: offer no more pages until a
				// query succeeds.
				a.SearchError.Set("搜索失败：" + err.Error())
				a.Next, a.More = nil, false
				a.bump()
				return
			}
			a.SearchError.Set("")
			if loadMore {
				a.Items = append(a.Items, page.Resources...)
			} else {
				a.Items = page.Resources
				a.shownPage = true
				a.shownKeyword = query.Keyword
				// A new page replaces the cells that followed the previous
				// previews, so their per-record signals go with it.
				a.thumbs = nil
				if navigation {
					a.Collections, a.Tags = navigationData.Collections, navigationData.Tags
					a.Counts = navigationData.Counts
					a.navigationNeeded = false
				}
			}
			a.Next = page.Next
			a.More = page.More
			a.keepChosen()
			a.bump()
		})
	}()
}

// More reports whether the query has rows after the page shown.
func (a *App) hasMore() bool { return a.More && a.Next != nil }

func (a *App) keepChosen() {
	// A batch selection can hold records a new page no longer shows; keeping
	// only what is visible means a batch action never changes an invisible
	// record by surprise.
	if a.Selected != nil {
		visible := make(map[string]bool, len(a.Items))
		for _, item := range a.Items {
			visible[item.ID] = true
		}
		var kept []string
		for _, id := range a.Selected.PeekKeys() {
			if visible[id] {
				kept = append(kept, id)
			}
		}
		if len(kept) != a.Selected.PeekLen() {
			a.Selected.Replace(kept...)
		}
	}
	chosen := a.Chosen.Peek()
	for _, item := range a.Items {
		if item.ID == chosen {
			return
		}
	}
	// The chosen record is no longer in the page: clear the selection rather
	// than let the detail show a record the list does not.
	if a.Selected != nil && a.Selected.PeekLen() > 0 {
		a.Chosen.Set(a.Selected.PeekKeys()[0])
		return
	}
	a.Chosen.Set("")
	a.Detail, a.DetailCollections, a.DetailTags = nil, nil, nil
	a.detailFor = ""
}

// selectResource chooses a record. The list, the grid, a right-click and the
// app's own actions all go through it, so the single selection, the batch
// selection and the inspector cannot disagree about what is selected.
func (a *App) selectResource(id string) {
	a.ensureSignals()
	a.Chosen.Set(id)
	if a.Selected == nil {
		return
	}
	if id == "" {
		a.Selected.Clear()
		return
	}
	a.Selected.Replace(id)
}

// selectForMenu chooses the record a context menu acts on, unless it is one
// of several chosen rows: then the menu speaks for the whole selection.
func (a *App) selectForMenu(id string) {
	if a.Selected != nil && a.Selected.PeekHas(id) && a.Selected.PeekLen() > 1 {
		return
	}
	a.selectResource(id)
}

// selectedIDs is a snapshot of the batch selection, in a stable order for the
// task that acts on it.
func (a *App) selectedIDs() []string {
	a.ensureSignals()
	return a.Selected.PeekKeys()
}

func (a *App) selectedCount() int {
	if a.Selected == nil {
		return 0
	}
	return a.Selected.PeekLen()
}

// followSelection keeps the inspector on a record the batch selection still
// holds, and follows the selection when it is emptied.
func (a *App) followSelection() {
	ui.WatchFunc(
		func() string {
			keys := a.Selected.Keys()
			slices.Sort(keys)
			return strings.Join(keys, "\x00")
		},
		func(joined, prev string) {
			if joined == prev {
				return
			}
			chosen := a.Chosen.Peek()
			if chosen != "" && a.Selected.PeekHas(chosen) {
				return
			}
			keys := a.Selected.PeekKeys()
			if len(keys) == 0 {
				a.Chosen.Set("")
				return
			}
			slices.Sort(keys)
			a.Chosen.Set(keys[0])
		},
		func(joined, prev string) bool { return joined == prev },
	)
}

// followChosen reads the detail of the record the choice moved to, wherever
// the choice came from: a click on a row, a key, a saved record or the app.
func (a *App) followChosen() {
	ui.Watch(func() string { return a.Chosen.Get() }, func(id, prev string) {
		if id == prev {
			return
		}
		a.reloadDetail()
	})
}

func (a *App) chosenID() string {
	if id := a.Chosen.Peek(); id != "" {
		return id
	}
	if a.Detail != nil {
		return a.Detail.ID
	}
	return ""
}

// reloadDetail reads the details of the chosen resource.
func (a *App) reloadDetail() {
	a.ensureSignals()
	id := a.Chosen.Peek()
	if a.Library == nil || a.Publish == nil || id == "" {
		a.Detail, a.DetailCollections, a.DetailTags = nil, nil, nil
		a.detailFor = ""
		a.bump()
		return
	}
	a.detailFor = id
	a.busyAdd(1)
	ctx, library := a.Context, a.Library
	go func() {
		resource, collections, tags, err := library.Details(ctx, id)
		a.Post(func() {
			if !a.Alive() {
				return
			}
			a.busyAdd(-1)
			// The selection may have moved on while this read was running:
			// its result describes a record the window no longer shows, so
			// dropping it keeps the detail and the actions built from it on
			// the chosen record.
			if a.Chosen.Peek() != id {
				return
			}
			if err != nil {
				if errors.Is(err, domain.ErrNotFound) {
					a.Detail, a.DetailCollections, a.DetailTags = nil, nil, nil
					a.Chosen.Set("")
					a.detailFor = ""
					a.bump()
					return
				}
				a.Notice.Set("读取详情失败：" + err.Error())
				a.bump()
				return
			}
			a.Detail, a.DetailCollections, a.DetailTags = &resource, collections, tags
			a.bump()
		})
	}()
}

// rememberSave keeps what the save learned so the published completion can
// say whether a duplicate was reused and select its record.
func (a *App) rememberSave(result service.SaveResult) {
	a.saved = &result
}

func (a *App) saveURL() {
	raw := strings.TrimSpace(a.URLDraft.Peek())
	kind := a.urlKind()
	if raw == "" {
		a.URLMessage.Set("请填写网址")
		return
	}
	library := a.Library
	if a.start(Task{Label: "保存" + kind.String(), Run: func(ctx context.Context) error {
		result, err := library.SaveWebsite(ctx, service.Draft{Type: kind, URL: raw})
		if err != nil {
			return err
		}
		a.rememberSave(result)
		return nil
	}}) {
		a.AddingURL.Set(false)
	}
}

func (a *App) editResource(item domain.Resource) {
	a.EditTarget = item.ID
	a.EditName.Set(item.Name)
	a.EditNote.Set(item.Note)
	a.Editing.Set(true)
}

func (a *App) edit() {
	id := a.EditTarget
	if id == "" {
		id = a.chosenID()
	}
	name, note := a.EditName.Peek(), a.EditNote.Peek()
	library := a.Library
	if a.start(Task{Label: "保存修改", Run: func(ctx context.Context) error {
		_, err := library.Edit(ctx, id, name, note)
		return err
	}}) {
		a.Editing.Set(false)
		a.EditTarget = ""
	}
}

func (a *App) remove() {
	a.removeResource(a.chosenID())
}

func (a *App) removeResource(id string) {
	if id == "" {
		return
	}
	library := a.Library
	a.start(Task{Label: "移入回收站", Run: func(ctx context.Context) error {
		return library.Delete(ctx, id)
	}, After: func() {
		a.Thumbs.invalidate(id)
	}})
}

// restoreResource takes a record out of the recycle bin.
func (a *App) restoreResource(id string) {
	if id == "" {
		return
	}
	library := a.Library
	a.start(Task{Label: "恢复收藏", Run: func(ctx context.Context) error {
		return library.RestoreDeleted(ctx, id)
	}})
}

// confirmPurge asks before one record leaves the library for good. The dialog
// is the explicit confirmation the permanent delete requires; Escape and
// Cancel both leave the record where it is.
func (a *App) confirmPurge(id, name string) {
	if id == "" {
		return
	}
	a.PurgeTarget, a.PurgeName = id, name
	a.Purging.Set(true)
}

// purge permanently removes the record named by confirmPurge.
func (a *App) purge() {
	id, library := a.PurgeTarget, a.Library
	if id == "" || library == nil {
		return
	}
	if a.start(Task{Label: "永久删除", Run: func(ctx context.Context) error {
		return library.Purge(ctx, id)
	}, After: func() {
		a.Thumbs.invalidate(id)
		if a.Chosen.Peek() == id {
			a.selectResource("")
		}
	}}) {
		a.Purging.Set(false)
		a.PurgeTarget, a.PurgeName = "", ""
	}
}

// askEmptyTrash asks before every record in the recycle bin is removed.
func (a *App) askEmptyTrash() { a.EmptyingTrash.Set(true) }

// emptyTrash permanently removes every record in the recycle bin.
func (a *App) emptyTrash() {
	library := a.Library
	var removed int
	if library == nil {
		return
	}
	if a.start(Task{Label: "清空回收站", Run: func(ctx context.Context) error {
		var err error
		removed, err = library.EmptyTrash(ctx)
		return err
	}, After: func() {
		// Every trashed record is gone, so any preview of one is stale.
		a.Thumbs.reset()
		a.thumbs = nil
		a.Icons = pageIcons{}
		a.selectResource("")
		if removed > 0 {
			a.Notice.Set("已永久删除 " + fmt.Sprint(removed) + " 条收藏")
		} else {
			a.Notice.Set("回收站已经是空的")
		}
	}}) {
		a.EmptyingTrash.Set(false)
	}
}

func (a *App) openChosen() {
	a.openResource(a.chosenID())
}

func (a *App) openResource(id string) {
	if id == "" {
		return
	}
	library := a.Library
	a.start(Task{Label: "打开资源", Run: func(ctx context.Context) error {
		return library.Open(ctx, id)
	}})
}

func (a *App) reveal() {
	a.revealResource(a.chosenID())
}

func (a *App) revealResource(id string) {
	if id == "" {
		return
	}
	library := a.Library
	a.start(Task{Label: "定位资源", Run: func(ctx context.Context) error {
		return library.Reveal(ctx, id)
	}})
}

func (a *App) refresh() {
	a.refreshResource(a.chosenID())
}

func (a *App) refreshResource(id string) {
	if id == "" {
		return
	}
	library := a.Library
	a.start(Task{Label: "刷新状态", Run: func(ctx context.Context) error {
		_, err := library.Refresh(ctx, id)
		return err
	}, After: func() {
		a.Thumbs.invalidate(id)
	}})
}

func (a *App) relocate(directory bool) {
	a.relocateResource(a.chosenID(), directory)
}

func (a *App) relocateResource(id string, directory bool) {
	choose, library := a.Choose, a.Library
	if id == "" || choose == nil {
		return
	}
	kind := domain.TypeFile
	if directory {
		kind = domain.TypeFolder
	}
	a.start(Task{Label: "重新定位", Run: func(ctx context.Context) error {
		path, err := choose(kind)
		if err != nil {
			return err
		}
		if path == "" {
			return nil
		}
		_, err = library.Relocate(ctx, id, path)
		return err
	}, After: func() {
		a.Thumbs.invalidate(id)
	}})
}

// startMoveCollection opens the move dialog for a collection, from the
// sidebar's section menu or a collection's own menu.
func (a *App) startMoveCollection(id string) {
	a.MoveTarget, a.MoveParent = id, ""
	a.MoveMessage.Set("")
	a.MovingCollection.Set(true)
}

// deleteCollection removes a collection after the service has confirmed it
// has no children; the refusal reaches the user as the failure reason and the
// navigation stays where it was.
func (a *App) deleteCollection(id string) {
	library := a.Library
	var vanished bool
	a.start(Task{Label: "删除集合", Run: func(ctx context.Context) error {
		err := library.DeleteCollection(ctx, id)
		if errors.Is(err, domain.ErrNotFound) {
			// The row is already gone, for instance removed in another
			// window: the list is right to refresh, but saying "deleted"
			// would be untrue.
			vanished = true
			return nil
		}
		return err
	}, After: func() {
		// Only a successful delete leaves the query showing a collection that
		// no longer exists; go back to everything.
		if a.Query.CollectionID == id {
			a.Query.CollectionID = ""
			a.syncFilter(a.collectionFilter, "")
		}
		if vanished {
			a.Notice.Set("该集合已不存在，界面已刷新")
		}
	}})
}

func (a *App) deleteTag(id string) {
	library := a.Library
	var vanished bool
	a.start(Task{Label: "删除标签", Run: func(ctx context.Context) error {
		err := library.DeleteTag(ctx, id)
		if errors.Is(err, domain.ErrNotFound) {
			vanished = true
			return nil
		}
		return err
	}, After: func() {
		if a.Query.TagID == id {
			a.Query.TagID = ""
			a.syncFilter(a.tagFilter, "")
		}
		if vanished {
			a.Notice.Set("该标签已不存在，界面已刷新")
		}
	}})
}

// batchRemove moves every selected record to the recycle bin. It never
// touches the files they refer to.
func (a *App) batchRemove() {
	ids := a.selectedIDs()
	if len(ids) == 0 {
		return
	}
	library := a.Library
	var result service.BatchResult
	if a.start(Task{Label: "批量移入回收站", Run: func(ctx context.Context) error {
		result = library.DeleteMany(ctx, ids)
		return nil
	}, After: func() {
		a.Notice.Set(result.Summary("批量移入回收站"))
		a.selectResource("")
	}}) {
		// The task owns the selection from here; clearing it now would hide
		// which records the result describes.
	}
}

// batchRefresh checks every selected record and reports how many could be
// checked.
func (a *App) batchRefresh() {
	ids := a.selectedIDs()
	if len(ids) == 0 {
		return
	}
	library := a.Library
	var result service.BatchResult
	a.start(Task{Label: "批量刷新状态", Run: func(ctx context.Context) error {
		result = library.RefreshMany(ctx, ids)
		return nil
	}, After: func() {
		a.Notice.Set(result.Summary("批量刷新状态"))
	}})
}

// openBatchTags starts the tag picker for the whole selection.
func (a *App) openBatchTags() {
	a.TagDraft.Set(nil)
	a.TagQuery.Set("")
	a.BatchAssigningTags.Set(true)
}

// saveBatchTags adds the chosen names to every selected record.
func (a *App) saveBatchTags() {
	ids := a.selectedIDs()
	if len(ids) == 0 {
		a.BatchAssigningTags.Set(false)
		return
	}
	names := slices.Clone(a.TagDraft.Peek())
	if pending := strings.TrimSpace(a.TagQuery.Peek()); pending != "" {
		names = append(names, pending)
	}
	library := a.Library
	var result service.BatchResult
	if a.start(Task{Label: "批量分配标签", Run: func(ctx context.Context) error {
		result = library.AddTagsToMany(ctx, ids, names)
		return nil
	}, After: func() {
		a.Notice.Set(result.Summary("批量分配标签"))
	}}) {
		a.BatchAssigningTags.Set(false)
		a.TagDraft.Set(nil)
		a.TagQuery.Set("")
	}
}

// openBatchCollections starts the collection picker for the whole selection.
func (a *App) openBatchCollections() {
	a.BatchCollectionDraft.Set(nil)
	a.BatchAssigningCollections.Set(true)
}

// toggleBatchCollection adds or removes one collection in the batch draft.
func (a *App) toggleBatchCollection(id string) {
	draft := slices.Clone(a.BatchCollectionDraft.Peek())
	if at := slices.Index(draft, id); at >= 0 {
		draft = slices.Delete(draft, at, at+1)
	} else {
		draft = append(draft, id)
	}
	a.BatchCollectionDraft.Set(draft)
}

func (a *App) inBatchCollection(id string) bool {
	return slices.Contains(a.BatchCollectionDraft.Peek(), id)
}

// saveBatchCollections adds the chosen collections to every selected record,
// keeping the collections each one already had.
func (a *App) saveBatchCollections() {
	ids := a.selectedIDs()
	collections := slices.Clone(a.BatchCollectionDraft.Peek())
	if len(ids) == 0 {
		a.BatchAssigningCollections.Set(false)
		return
	}
	library := a.Library
	var result service.BatchResult
	if a.start(Task{Label: "批量分配集合", Run: func(ctx context.Context) error {
		result = library.AddCollectionsToMany(ctx, ids, collections)
		return nil
	}, After: func() {
		a.Notice.Set(result.Summary("批量分配集合"))
	}}) {
		a.BatchAssigningCollections.Set(false)
		a.BatchCollectionDraft.Set(nil)
	}
}
