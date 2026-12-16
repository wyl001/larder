package ui

import (
	"context"
	"fmt"
	"strings"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"

	"github.com/egoist/mygo/ui"
)

// Quick is the state of the quick-capture window: the fields of one new
// bookmark. The window opens on a global shortcut, saves through the same
// service as the main window and hides again.
//
// The clipboard is read only when the user presses "粘贴". Opening the
// window, the shortcut callback, app start and background tasks never read
// it: requirement 07 makes the paste itself the boundary. ReadClipboard is
// injected so a test can count the calls that happen.
type Quick struct {
	Library *service.Library

	// Rev publishes a change to the plain fields below, as App.Rev does for
	// the main window.
	Rev *ui.Signal[uint64]
	// Busy and Message are signals the window binds to, so a save in flight
	// and its outcome show without rebuilding the form.
	Busy    *ui.Signal[bool]
	Message *ui.Signal[string]
	// The fields the user edits are signals, shared with the widgets.
	Draft struct {
		Type        *ui.Signal[domain.Type]
		Path        *ui.Signal[string]
		URL         *ui.Signal[string]
		Name        *ui.Signal[string]
		Note        *ui.Signal[string]
		Tags        *ui.Signal[string]
		Collections *ui.Signal[[]string]
	}

	// Type is what the user is adding. A local type takes Path from the
	// file dialog, a web type takes URL typed or pasted by the user.
	// Choices is the collection list the picker shows, read when the
	// window opens: a view must not query the library. It is kept between
	// summons until the main window says the tree changed, so pressing the
	// shortcut twice does not read it twice.
	Choices []*service.CollectionNode
	// choicesValid says Choices describes the tree the library had when it
	// was read, and choicesGen counts the invalidations so a result that
	// raced one is not marked valid.
	choicesValid bool
	choicesGen   int
	// collectionBoxes holds one check box signal per collection, so the
	// picker's boxes follow the draft.
	collectionBoxes map[string]*ui.Signal[bool]

	// Publish runs fn on the main thread; Live reports whether the window
	// still exists; Hide hides it again. OnSaved tells the main window that
	// a record changed, so its list and navigation describe the library both
	// windows share. Showing and focusing the window is the app's job: Open
	// only refreshes the form, so the two cannot call each other.
	Publish func(func())
	Live    func() bool
	Choose  func(kind domain.Type) (string, error)
	Hide    func()
	// OnSaved reports a completed save and what to tell the user. The window
	// hides itself on success, so it cannot show the message itself: the
	// app shows it where it stays visible.
	OnSaved func(message string)

	// ReadClipboard returns the clipboard's text. Only the paste button
	// and the paste shortcut call it.
	ReadClipboard func() string

	// Context is the window's lifetime.
	Context context.Context
}

// NewQuick returns the state of the quick window over library.
func NewQuick(library *service.Library) *Quick {
	q := &Quick{Library: library}
	q.ensureSignals()
	return q
}

// ensureSignals makes the signals the window binds to, once. A test may build
// a Quick by hand, so every entry point calls this before it reads them.
func (q *Quick) ensureSignals() {
	if q.Rev != nil {
		return
	}
	q.Rev = ui.NewSignal[uint64](0)
	q.Busy = ui.NewSignal(false)
	q.Message = ui.NewSignal("")
	q.Draft.Type = ui.NewSignal(domain.TypeURL)
	q.Draft.Path = ui.NewSignal("")
	q.Draft.URL = ui.NewSignal("")
	q.Draft.Name = ui.NewSignal("")
	q.Draft.Note = ui.NewSignal("")
	q.Draft.Tags = ui.NewSignal("")
	q.Draft.Collections = ui.NewSignalFunc([]string(nil), nil)
}

// bump publishes a change to the plain fields.
func (q *Quick) bump() { q.Rev.Update(func(n uint64) uint64 { return n + 1 }) }

// bound is a binding over the plain model, as App.bound is.
func (q *Quick) bound[T any](fn func() T) func() T {
	return func() T {
		q.Rev.Get()
		return fn()
	}
}

// Type is what the user is adding.
func (q *Quick) Type() domain.Type {
	q.ensureSignals()
	return q.Draft.Type.Peek()
}

// setType chooses the resource kind the form saves.
func (q *Quick) setType(kind domain.Type) {
	q.ensureSignals()
	q.Draft.Type.Set(kind)
}

// URL, Path, Name, Note and Tags read the form's text.
func (q *Quick) URL() string           { q.ensureSignals(); return q.Draft.URL.Peek() }
func (q *Quick) Path() string          { q.ensureSignals(); return q.Draft.Path.Peek() }
func (q *Quick) Name() string          { q.ensureSignals(); return q.Draft.Name.Peek() }
func (q *Quick) Note() string          { q.ensureSignals(); return q.Draft.Note.Peek() }
func (q *Quick) Tags() string          { q.ensureSignals(); return q.Draft.Tags.Peek() }
func (q *Quick) Collections() []string { q.ensureSignals(); return q.Draft.Collections.Peek() }

// reset clears the fields once a save succeeded, so the next summon starts
// on an empty form.
func (q *Quick) reset() {
	q.ensureSignals()
	q.Draft.Path.Set("")
	q.Draft.URL.Set("")
	q.Draft.Name.Set("")
	q.Draft.Note.Set("")
	q.Draft.Tags.Set("")
	q.Draft.Collections.Set(nil)
	for _, box := range q.collectionBoxes {
		box.Set(false)
	}
	q.Message.Set("")
}

// Open refreshes the form and the collection list. It does not show or
// focus the window: the app calls Open and then shows the window, so neither
// step can call the other.
//
// Repeated calls keep what the user typed: a second shortcut press is not a
// request to discard the draft.
func (q *Quick) Open() {
	q.ensureSignals()
	if q.Busy.Peek() {
		return
	}
	q.Message.Set("")
	q.loadChoices()
}

// save writes the draft through the library and hides the window when it
// worked. A failure keeps the window, every field and the reason, so the
// user does not retype a bookmark.
func (q *Quick) save() {
	q.ensureSignals()
	if q.Busy.Peek() || q.Library == nil || q.Publish == nil {
		return
	}
	draft := service.Draft{Type: q.Type(), Name: q.Draft.Name.Peek(), Note: q.Draft.Note.Peek()}
	switch draft.Type {
	case domain.TypeURL, domain.TypeGitRepo:
		draft.URL = strings.TrimSpace(q.Draft.URL.Peek())
		if draft.URL == "" {
			q.Message.Set("请填写网址")
			return
		}
	case domain.TypeFile, domain.TypeFolder, domain.TypeImage, domain.TypeVideo:
		draft.Path = strings.TrimSpace(q.Draft.Path.Peek())
		if draft.Path == "" {
			q.Message.Set("请先选择" + draft.Type.String())
			return
		}
	default:
		q.Message.Set("不支持的资源类型")
		return
	}
	collections := append([]string(nil), q.Draft.Collections.Peek()...)
	tags := strings.Fields(q.Draft.Tags.Peek())
	library, publish := q.Library, q.Publish
	q.Busy.Set(true)
	q.Message.Set("")
	ctx := q.context()
	// A link uses SaveWebsite: the page title and icon are read when the
	// site answers, and a site that does not answer saves the address as
	// before without blocking.
	go func() {
		var result service.SaveResult
		var err error
		if draft.Type == domain.TypeURL || draft.Type == domain.TypeGitRepo {
			result, err = library.SaveWebsite(ctx, draft)
		} else {
			result, err = library.Save(ctx, draft)
		}
		if err == nil {
			// SetResourceCollections and SetResourceTags replace the whole
			// set, but requirement 01 says a second save of the same
			// reference may only add what the user chose: the record keeps
			// the collections and tags it already had. Merge with what is
			// stored rather than sending only this form's choices.
			err = addCollections(ctx, library, result.Resource.ID, collections)
		}
		if err == nil && len(tags) > 0 {
			err = addTags(ctx, library, result.Resource.ID, tags)
		}
		publish(func() {
			if !q.Alive() {
				return
			}
			q.Busy.Set(false)
			if err != nil {
				q.Message.Set("保存失败：" + err.Error())
				return
			}
			message := "已保存：" + result.Resource.Name
			if !result.Created {
				message = "已收藏（复用原记录）：" + result.Resource.Name
			}
			q.reset()
			if q.OnSaved != nil {
				// The main window shows the same library: it reads again so
				// its list is not stale, and it shows the message, because
				// this window is about to hide.
				q.OnSaved(message)
			}
			if q.Hide != nil {
				q.Hide()
			}
		})
	}()
}

// InvalidateChoices marks the collection list stale, so the next Open reads
// it again. The main window calls it after a task that may have changed the
// tree; without it, summoning the window only to paste a link would read the
// whole tree every time.
func (q *Quick) InvalidateChoices() {
	q.choicesGen++
	q.choicesValid = false
}

// loadChoices reads the collection tree off the main thread, as the main
// window does, and publishes it for the picker. A valid list is reused.
func (q *Quick) loadChoices() {
	library, publish := q.Library, q.Publish
	if library == nil || publish == nil {
		return
	}
	if q.choicesValid {
		return
	}
	gen := q.choicesGen
	// Read the context on the main thread with the other fields, so the
	// worker does not touch app state that a later change could move under
	// it.
	ctx := q.context()
	go func() {
		collections, err := library.Collections(ctx)
		publish(func() {
			if !q.Alive() {
				return
			}
			if err != nil {
				q.Message.Set("读取集合失败：" + err.Error())
				return
			}
			// A change invalidated the list while this read ran: its result
			// may predate it, so it is not marked valid and the next Open
			// reads again rather than showing a tree the library no longer
			// has.
			if gen != q.choicesGen {
				return
			}
			q.Choices = collections
			q.choicesValid = true
			q.bump()
		})
	}()
}

func (q *Quick) context() context.Context {
	if q.Context != nil {
		return q.Context
	}
	return context.Background()
}

// Alive reports whether results may still be published.
func (q *Quick) Alive() bool {
	if q.Context != nil && q.Context.Err() != nil {
		return false
	}
	return q.Live == nil || q.Live()
}

// addCollections adds the chosen collections to those the record already
// belongs to. Nothing to add means no write at all, so a save that picks no
// collection does not clear the record's existing ones.
func addCollections(ctx context.Context, library *service.Library, resourceID string, chosen []string) error {
	if len(chosen) == 0 {
		return nil
	}
	current, err := library.CollectionsOf(ctx, resourceID)
	if err != nil {
		return err
	}
	merged := make([]string, 0, len(current)+len(chosen))
	seen := map[string]bool{}
	for _, collection := range current {
		if !seen[collection.ID] {
			seen[collection.ID] = true
			merged = append(merged, collection.ID)
		}
	}
	for _, id := range chosen {
		if !seen[id] {
			seen[id] = true
			merged = append(merged, id)
		}
	}
	return library.SetResourceCollections(ctx, resourceID, merged)
}

// addTags adds the chosen tag names to the record's existing tags. Same
// rule as addCollections: a save that names no tag leaves the stored tags
// alone.
func addTags(ctx context.Context, library *service.Library, resourceID string, chosen []string) error {
	if len(chosen) == 0 {
		return nil
	}
	current, err := library.TagsOf(ctx, resourceID)
	if err != nil {
		return err
	}
	merged := make([]string, 0, len(current)+len(chosen))
	seen := map[string]bool{}
	for _, tag := range current {
		if !seen[tag.Name] {
			seen[tag.Name] = true
			merged = append(merged, tag.Name)
		}
	}
	for _, name := range chosen {
		if !seen[name] {
			seen[name] = true
			merged = append(merged, name)
		}
	}
	_, err = library.SetResourceTags(ctx, resourceID, merged)
	return err
}

// dropFiles takes files or folders dragged from the system into the quick
// window: the first one becomes the chosen path and the form switches to its
// kind (folder or file), so "保存" is one click away. The window stays open
// until the user saves or cancels, as after choosing from the dialog.
func (q *Quick) dropFiles(paths []string) {
	q.ensureSignals()
	if q.Busy.Peek() {
		return
	}
	drafts := service.DropDrafts(paths)
	if len(drafts) == 0 {
		return
	}
	first := drafts[0]
	q.Draft.Type.Set(first.Type)
	q.Draft.Path.Set(first.Path)
	if len(drafts) > 1 {
		q.Message.Set(fmt.Sprintf("已填入第 1 项，其余 %d 项请保存后再次拖入", len(drafts)-1))
		return
	}
	q.Message.Set("")
}
