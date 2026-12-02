package ui

import (
	"context"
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

	// Type is what the user is adding. A local type takes Path from the
	// file dialog, a web type takes URL typed or pasted by the user.
	Type domain.Type
	Path string
	URL  string
	Name string
	Note string

	// Collections holds the identifiers the resource belongs to, Tags the
	// names it carries; the service creates a tag name that does not exist
	// yet, as the main window's tag dialog does.
	Collections []string
	Tags        string

	// Choices is the collection list the picker shows, read when the
	// window opens: a view must not query the library.
	Choices []*service.CollectionNode

	Message string
	Busy    bool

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
	return &Quick{Library: library, Type: domain.TypeURL}
}

// reset clears the fields once a save succeeded, so the next summon starts
// on an empty form.
func (q *Quick) reset() {
	q.Path, q.URL = "", ""
	q.Name, q.Note, q.Tags = "", "", ""
	q.Collections = nil
	q.Message = ""
}

// Open refreshes the form and the collection list. It does not show or
// focus the window: the app calls Open and then shows the window, so neither
// step can call the other.
//
// Repeated calls keep what the user typed: a second shortcut press is not a
// request to discard the draft.
func (q *Quick) Open() {
	if q.Busy {
		return
	}
	q.Message = ""
	q.loadChoices()
}

// loadChoices reads the collection tree off the main thread, as the main
// window does, and publishes it for the picker.
func (q *Quick) loadChoices() {
	library, publish := q.Library, q.Publish
	if library == nil || publish == nil {
		return
	}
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
				q.Message = "读取集合失败：" + err.Error()
				return
			}
			q.Choices = collections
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

// View builds one frame of the quick window.
func (q *Quick) View(c *ui.Context) {
	if q.Type == "" {
		q.Type = domain.TypeURL
	}
	t := applyProductTheme(c)
	if !q.Busy && c.Shortcut(0, ui.KeyEscape) && q.Hide != nil {
		q.Hide()
	}
	ui.Column(c).Fill().Background(t.Theme.Background).Children(func() {
		ui.Row(c).Padding(20, 20, 12, 20).Gap(10).AlignItems(ui.Center).Children(func() {
			brandMark(c, t)
			ui.Column(c).Grow(1).Gap(1).Children(func() {
				ui.Text(c, "快速收藏").FontSize(18).FontWeight(600)
				ui.Text(c, "保存后自动收起，不打断当前工作。").FontSize(11).TextColor(t.Theme.TextMuted)
			})
		})
		ui.Scroll(c).Grow(1).Padding(0, 20).Children(func() {
			ui.Column(c).Gap(12).Children(func() {
				q.typePicker(c, t)
				q.referenceField(c, t)
				ui.TextInput(c, &q.Name).Label("标题").Placeholder("留空则使用文件名或网址")
				ui.TextArea(c, &q.Note).Label("备注").Lines(2, 5)
				q.collectionPicker(c, t)
				ui.TextInput(c, &q.Tags).Label("标签（用空格分隔）").Placeholder("工作 资料")
			})
		})
		ui.Column(c).Padding(12, 20, 18, 20).Gap(8).BorderWidth(1, 0, 0, 0).BorderColor(t.Hairline).Children(func() {
			if q.Message != "" {
				ui.Row(c).Gap(6).Children(func() {
					ui.Icon(c, icon("alert-triangle")).Size(14, 14).TextColor(t.Theme.Warning)
					ui.Text(c, q.Message).FontSize(11).TextColor(t.Theme.TextMuted)
				})
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Disabled(q.Busy).Clicked() && q.Hide != nil {
					q.Hide()
				}
				save := primaryAction(c, "保存", "check")
				if save.Clicked() {
					q.save()
				}
				save.Disabled(q.Busy)
			})
			if q.Busy {
				ui.Row(c).Gap(8).Children(func() {
					ui.Spinner(c)
					ui.Text(c, "正在保存…").TextColor(t.Theme.TextMuted).FontSize(11)
				})
			}
		})
	})
}

func (q *Quick) typePicker(c *ui.Context, t themeTokens) {
	ui.Text(c, "资源类型").FontSize(11).FontWeight(600).TextColor(t.Theme.TextMuted)
	ui.Grid(c).Columns(3).Gap(8).Children(func() {
		for _, kind := range []domain.Type{
			domain.TypeURL, domain.TypeGitRepo, domain.TypeFile,
			domain.TypeFolder, domain.TypeImage, domain.TypeVideo,
		} {
			tile := ui.RadioBase(c, &q.Type, kind).Label(kind.String())
			tile.Height(44).Padding(7, 9).Radius(9).Gap(8).AlignItems(ui.Center).
				Border(1, t.Theme.Border).Background(t.Theme.Surface)
			if q.Type == kind {
				tile.Background(t.AccentSoft).Border(1, t.Theme.Accent.Alpha(0.55))
			} else if tile.Hovered() {
				tile.Background(t.Theme.SurfaceHover)
			}
			tile.Children(func() {
				svg, fg, _ := typeVisual(t, kind)
				ui.Icon(c, svg).Size(17, 17).TextColor(fg)
				ui.Text(c, kind.String()).FontSize(12).SingleLine()
			})
		}
	})
}

func (q *Quick) referenceField(c *ui.Context, t themeTokens) {
	if q.Type.Link() {
		ui.Text(c, "链接").FontSize(11).FontWeight(600).TextColor(t.Theme.TextMuted)
		ui.Row(c).Gap(8).Children(func() {
			input := ui.TextInput(c, &q.URL).Label("网址").
				Placeholder("https://example.com").AutoFocus().Grow(1)
			if input.Submitted() && !q.Busy {
				q.save()
			}
			if ui.Button(c, "粘贴").Disabled(q.Busy).Clicked() {
				q.paste()
			}
		})
		return
	}
	ui.Text(c, "位置").FontSize(11).FontWeight(600).TextColor(t.Theme.TextMuted)
	ui.Row(c).Gap(8).Height(38).Padding(0, 4).Children(func() {
		ui.Icon(c, icon("folder")).Size(16, 16).TextColor(t.Theme.TextMuted)
		ui.Text(c, q.pathLabel()).Grow(1).SingleLine().FontSize(12).TextColor(t.Theme.TextMuted)
		if ui.Button(c, "选择…").Disabled(q.Busy).Clicked() {
			q.chooseLocal()
		}
	})
}

// pathLabel names the chosen local path, or says none is chosen.
func (q *Quick) pathLabel() string {
	if strings.TrimSpace(q.Path) == "" {
		return "尚未选择" + q.Type.String()
	}
	return q.Path
}

// collectionPicker draws one toggle per collection: the resource may
// belong to several, and clicking again removes it.
func (q *Quick) collectionPicker(c *ui.Context, t themeTokens) {
	flat := flattenCollections(q.Choices, nil)
	ui.Text(c, "集合").FontSize(11).FontWeight(600).TextColor(t.Theme.TextMuted)
	if len(flat) == 0 {
		ui.Text(c, "还没有集合，将只保存到「全部资源」").TextColor(t.TextFaint).FontSize(11)
		return
	}
	ui.Row(c).Gap(4).Wrap().Children(func() {
		for _, collection := range flat {
			checked := q.hasCollection(collection.ID)
			box := ui.Checkbox(c, &checked, collection.Name).Disabled(q.Busy).Changed()
			if box {
				q.setCollection(collection.ID, checked)
			}
		}
	})
}

func (q *Quick) hasCollection(id string) bool {
	for _, known := range q.Collections {
		if known == id {
			return true
		}
	}
	return false
}

func (q *Quick) setCollection(id string, member bool) {
	kept := make([]string, 0, len(q.Collections)+1)
	for _, known := range q.Collections {
		if known == id {
			continue
		}
		kept = append(kept, known)
	}
	if member {
		kept = append(kept, id)
	}
	q.Collections = kept
}

// paste reads the clipboard for the user: the only place in the app that
// does. The design restricts this field to a web address, so text that is
// not an http/https address is reported instead of pasted, rather than
// failing later at save time.
func (q *Quick) paste() {
	if q.ReadClipboard == nil {
		return
	}
	text := strings.TrimSpace(q.ReadClipboard())
	if text == "" {
		q.Message = "剪贴板中没有文本"
		return
	}
	if !looksLikeAddress(text) {
		q.Message = "剪贴板内容不是网址"
		return
	}
	q.URL = text
	q.Message = ""
}

// looksLikeAddress reports whether text is a web address the quick window
// accepts when pasted.
func looksLikeAddress(text string) bool {
	lower := strings.ToLower(text)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

// chooseLocal opens the system's dialog off the main thread and keeps the
// chosen path. A canceled dialog leaves the form as it was.
func (q *Quick) chooseLocal() {
	choose := q.Choose
	if choose == nil || q.Busy {
		return
	}
	kind := q.Type
	q.Busy = true
	publish := q.Publish
	if publish == nil {
		q.Busy = false
		return
	}
	go func() {
		path, err := choose(kind)
		publish(func() {
			if !q.Alive() {
				return
			}
			q.Busy = false
			if err != nil {
				q.Message = err.Error()
				return
			}
			if path != "" {
				q.Path = path
			}
		})
	}()
}

// save writes the draft through the library and hides the window when it
// worked. A failure keeps the window, every field and the reason, so the
// user does not retype a bookmark.
func (q *Quick) save() {
	if q.Busy || q.Library == nil || q.Publish == nil {
		return
	}
	draft := service.Draft{Type: q.Type, Name: q.Name, Note: q.Note}
	switch q.Type {
	case domain.TypeURL, domain.TypeGitRepo:
		draft.URL = strings.TrimSpace(q.URL)
		if draft.URL == "" {
			q.Message = "请填写网址"
			return
		}
	case domain.TypeFile, domain.TypeFolder, domain.TypeImage, domain.TypeVideo:
		draft.Path = strings.TrimSpace(q.Path)
		if draft.Path == "" {
			q.Message = "请先选择" + q.Type.String()
			return
		}
	default:
		q.Message = "不支持的资源类型"
		return
	}
	collections := append([]string(nil), q.Collections...)
	tags := strings.Fields(q.Tags)
	library, publish := q.Library, q.Publish
	q.Busy = true
	q.Message = ""
	ctx := q.context()
	go func() {
		result, err := library.Save(ctx, draft)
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
			q.Busy = false
			if err != nil {
				q.Message = "保存失败：" + err.Error()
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
