package ui

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"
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
	if a.Busy {
		// The window runs one task at a time. Saying so is better than
		// dropping the request silently; a dialog keeps the user's input.
		a.Notice = "正在处理上一项操作，请稍候再试"
		return false
	}
	if a.Publish == nil || a.Library == nil {
		return false
	}
	a.busyAdd(1)
	a.Notice = ""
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
			switch {
			case err != nil:
				a.Notice = task.Label + "失败：" + err.Error()
			case saved != nil && !saved.Created:
				a.Notice = task.Label + "完成 · 已收藏（复用原记录）：" + saved.Resource.Name
				a.Chosen = saved.Resource.ID
			case saved != nil:
				a.Notice = task.Label + "完成 · 已添加：" + saved.Resource.Name
				a.Chosen = saved.Resource.ID
			default:
				a.Notice = task.Label + "完成"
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
		})
	}()
	return true
}

// keywordPending reports whether the typed keyword has not been searched yet.
func (a *App) keywordPending() bool {
	if a.Library == nil || a.Publish == nil {
		return false
	}
	return strings.ToLower(strings.TrimSpace(a.Keyword)) != strings.ToLower(a.appliedKeyword)
}

// startSearch applies the typed keyword and reads the first page.
func (a *App) startSearch() {
	a.appliedKeyword = strings.TrimSpace(a.Keyword)
	a.Query.Keyword = a.appliedKeyword
	a.Query.After = nil
	a.reload()
}

// queryEdited reads the first page of the changed query: a selector or a
// navigation click is a deliberate choice, so it needs no typing pause.
func (a *App) queryEdited() {
	a.Query.After = nil
	a.reload()
}

// chooseType, chooseCollection and chooseTag are the navigation presets: each
// narrows the query to one dimension, clears the other filters and keeps the
// keyword the user typed.
func (a *App) chooseType(t domain.Type) {
	a.Query.Type, a.Query.CollectionID, a.Query.TagID = t, "", ""
	a.queryEdited()
}

func (a *App) chooseCollection(collection domain.Collection) {
	a.Query.Type, a.Query.TagID = "", ""
	a.Query.CollectionID = collection.ID
	a.queryEdited()
}

func (a *App) chooseTag(tag domain.Tag) {
	a.Query.Type, a.Query.CollectionID = "", ""
	a.Query.TagID = tag.ID
	a.queryEdited()
}

// chooseNothing clears every filter and the keyword, back to the whole
// library.
func (a *App) chooseNothing() {
	a.Query = domain.Query{}
	a.Keyword, a.appliedKeyword = "", ""
	a.queryEdited()
}

// clearFilter removes one navigation dimension while keeping the keyword and
// the other dimensions.
func (a *App) clearFilter(dimension string) {
	switch dimension {
	case "type":
		a.Query.Type = ""
	case "collection":
		a.Query.CollectionID = ""
	case "tag":
		a.Query.TagID = ""
	default:
		return
	}
	a.queryEdited()
}

// clearSearchKeyword clears the field and its applied query immediately; the
// normal typing pause is for typing, not for pressing the chip's remove.
func (a *App) clearSearchKeyword() {
	a.Keyword, a.appliedKeyword, a.lastKeyword = "", "", ""
	a.Query.Keyword = ""
	a.queryEdited()
}

// loadMore appends the next page of the same query. It keeps the rows already
// shown, so the user can continue reading while the next page loads.
func (a *App) loadMore() {
	if a.Next == nil || a.Searching {
		// The button is disabled while a query runs; refusing here too keeps
		// a direct caller from asking for the same page twice.
		return
	}
	a.fetch(true)
}

// reload reads the first page of the current query and the navigation lists
// in one task, so the list, the tree and the filters all describe the same
// state.
func (a *App) reload() { a.fetch(false) }

// fetch reads the library for the query, starting at its first page or after
// the last one shown. Only the newest fetch publishes; an older one whose
// result arrives late is discarded, so an old page cannot replace a newer
// query or append rows the user no longer asked for.
func (a *App) fetch(loadMore bool) {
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
	a.Searching = true
	// The placeholder clock starts on the first frame this query is drawn at,
	// not here: a fetch may start outside a frame, from a posted task.
	a.searchingSince = time.Time{}
	library := a.Library
	query := a.Query
	if loadMore {
		query.After = a.Next
	} else {
		query.After = nil
	}
	go func() {
		page, err := library.Search(workCtx, query)
		var navigation service.Navigation
		if err == nil && !loadMore {
			navigation, err = library.Navigation(workCtx)
		}
		a.Post(func() {
			if !a.Alive() || seq != a.seq {
				// A newer fetch owns the list now; this result describes an
				// older query.
				return
			}
			a.Searching = false
			a.searchingSince = time.Time{}
			if err != nil {
				// A search failure is kept apart from the task notices: the
				// reload that follows every write task must not wipe the
				// message that says a write failed.
				if loadMore {
					// The rows already shown stay: a failed next page must
					// not empty the list the user is reading.
					a.SearchError = "加载更多失败：" + err.Error()
					return
				}
				// The rows still shown belong to the previous query, so its
				// cursor cannot continue them: offer no more pages until a
				// query succeeds.
				a.SearchError = "搜索失败：" + err.Error()
				a.Next, a.More = nil, false
				return
			}
			a.SearchError = ""
			if loadMore {
				a.Items = append(a.Items, page.Resources...)
			} else {
				a.Items = page.Resources
				a.shownPage = true
				a.shownKeyword = query.Keyword
				a.Collections, a.Tags = navigation.Collections, navigation.Tags
				a.Counts = navigation.Counts
			}
			a.Next = page.Next
			a.More = page.More
			a.keepChosen()
		})
	}()
}

// More reports whether the query has rows after the page shown.
func (a *App) hasMore() bool { return a.More && a.Next != nil }

func (a *App) keepChosen() {
	for _, item := range a.Items {
		if item.ID == a.Chosen {
			return
		}
	}
	// The chosen record is no longer in the page: clear the selection rather
	// than let the detail show a record the list does not.
	a.Chosen = ""
	a.Detail, a.DetailCollections, a.DetailTags = nil, nil, nil
}

func (a *App) selectResource(id string) {
	if id == a.Chosen {
		return
	}
	a.Chosen = id
	a.reloadDetail()
}

func (a *App) chosenID() string {
	if a.Chosen != "" {
		return a.Chosen
	}
	if a.Detail != nil {
		return a.Detail.ID
	}
	return ""
}

// reloadDetail reads the details of the chosen resource.
func (a *App) reloadDetail() {
	if a.Library == nil || a.Publish == nil || a.Chosen == "" {
		a.Detail, a.DetailCollections, a.DetailTags = nil, nil, nil
		return
	}
	id := a.Chosen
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
			if a.Chosen != id {
				return
			}
			if err != nil {
				if errors.Is(err, domain.ErrNotFound) {
					a.Detail, a.DetailCollections, a.DetailTags, a.Chosen = nil, nil, nil, ""
					return
				}
				a.Notice = "读取详情失败：" + err.Error()
				return
			}
			a.Detail, a.DetailCollections, a.DetailTags = &resource, collections, tags
		})
	}()
}

// rememberSave keeps what the save learned so the published completion can
// say whether a duplicate was reused and select its record.
func (a *App) rememberSave(result service.SaveResult) {
	a.saved = &result
}

func (a *App) saveURL() {
	raw := strings.TrimSpace(a.URLDraft)
	kind := a.urlKind()
	if raw == "" {
		a.URLMessage = "请填写网址"
		return
	}
	library := a.Library
	if a.start(Task{Label: "保存" + kind.String(), Run: func(ctx context.Context) error {
		result, err := library.Save(ctx, service.Draft{Type: kind, URL: raw})
		if err != nil {
			return err
		}
		a.rememberSave(result)
		return nil
	}}) {
		a.AddingURL = false
	}
}

func (a *App) editResource(item domain.Resource) {
	a.EditTarget = item.ID
	a.EditName, a.EditNote = item.Name, item.Note
	a.Editing = true
}

func (a *App) edit() {
	id := a.EditTarget
	if id == "" {
		id = a.chosenID()
	}
	name, note := a.EditName, a.EditNote
	library := a.Library
	if a.start(Task{Label: "保存修改", Run: func(ctx context.Context) error {
		_, err := library.Edit(ctx, id, name, note)
		return err
	}}) {
		a.Editing = false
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
	a.start(Task{Label: "删除收藏", Run: func(ctx context.Context) error {
		return library.Delete(ctx, id)
	}, After: func() {
		a.Thumbs.invalidate(id)
	}})
}

func (a *App) open() {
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
		}
		if vanished {
			a.Notice = "该集合已不存在，界面已刷新"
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
		}
		if vanished {
			a.Notice = "该标签已不存在，界面已刷新"
		}
	}})
}
