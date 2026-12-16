package ui

import (
	"strings"

	"github.com/wyl001/larder/internal/domain"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// View builds the quick-capture window. MyGo runs it once; the form's fields
// and the state it shows are signals, so a save in flight repaints the bar
// without touching what is being typed.
func (q *Quick) View() {
	q.ensureSignals()
	c := ui.Current()
	installProductTheme(c)
	ui.Shortcut(0, ui.KeyEscape, func() {
		if !q.Busy.Peek() && q.Hide != nil {
			q.Hide()
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).OnFileDrop(func(files []string) {
		q.dropFiles(files)
	}).Children(func() {
		ui.Row().Style(s.Padding(20, 20, 12, 20), s.Gap(10), s.Align(s.Center)).Children(func() {
			brandMark()
			ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
				ui.Text("快速收藏").Style(s.FontSize(18), s.FontWeight(s.Semibold))
				ui.Text("保存后自动收起，不打断当前工作。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
		})
		ui.ScrollView().Style(s.Grow(1), s.Padding(0, 20)).Children(func() {
			ui.Column().Style(s.Gap(12)).Children(func() {
				q.typePicker()
				ui.Dynamic(func() {
					q.Draft.Type.Get()
					q.referenceField()
				})
				ui.TextInput(q.Draft.Name).Placeholder("留空则使用文件名或网址").Label("标题")
				ui.TextArea(q.Draft.Note).Lines(2, 5).Label("备注")
				q.collectionPicker()
				ui.TextInput(q.Draft.Tags).Placeholder("工作 资料").Label("标签（用空格分隔）")
			})
		})
		ui.Column().Style(
			s.Padding(12, 20, 18, 20), s.Gap(8),
			s.BorderColor(palette.Hairline), s.BorderWidth(1, 0, 0, 0),
		).Children(func() {
			ui.Show(func() bool { return q.Message.Get() != "" }, func() {
				ui.Row().Style(s.Gap(6)).Children(func() {
					ui.Icon(icon("alert-triangle")).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Warning))
					ui.Text(q.Message).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
			})
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				cancel := ui.Button("取消").Disabled(q.Busy)
				cancel.OnClick(func() {
					if q.Hide != nil {
						q.Hide()
					}
				})
				save := primaryAction("保存", "check")
				save.OnClick(func() { q.save() })
				save.Disabled(q.Busy)
			})
			ui.Show(func() bool { return q.Busy.Get() }, func() {
				ui.Row().Style(s.Gap(8)).Children(func() {
					ui.Spinner()
					ui.Text("正在保存…").Style(s.TextColor(s.Palette.TextMuted), s.FontSize(11))
				})
			})
		})
	})
}

func (q *Quick) typePicker() {
	ui.Text("资源类型").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
	ui.Box().Style(s.Columns(s.Repeat(3, s.Fr(1))), s.Gap(8)).Children(func() {
		for _, kind := range []domain.Type{
			domain.TypeURL, domain.TypeGitRepo, domain.TypeFile,
			domain.TypeFolder, domain.TypeImage, domain.TypeVideo,
		} {
			kind := kind
			tile := ui.RadioBase(q.Draft.Type, kind).Label(kind.String())
			tile.Style(dynamicAttr(func() s.Attr {
				base := s.Of(
					s.Height(44), s.Padding(7, 9), s.Radius(9), s.Gap(8), s.Align(s.Center),
					s.BorderWidth(1), s.Background(s.Palette.Surface),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
				)
				if q.Draft.Type.Get() == kind {
					return s.Of(base, s.Background(palette.AccentSoft), s.BorderColor(s.Palette.Accent.Alpha(0.55)))
				}
				return s.Of(base, s.BorderColor(s.Palette.Border))
			}))
			tile.Children(func() {
				svg, fg, _ := typeVisual(kind)
				ui.Icon(svg).Style(s.Width(17), s.Height(17), s.TextColor(fg))
				ui.Text(kind.String()).Style(s.FontSize(12), s.NoWrap(true))
			})
		}
	})
}

func (q *Quick) referenceField() {
	if q.Draft.Type.Get().Link() {
		ui.Text("链接").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Gap(8)).Children(func() {
			input := ui.TextInput(q.Draft.URL)
			input.Placeholder("https://example.com").Label("网址").AutoFocus().Style(s.Grow(1))
			input.OnSubmit(func() {
				if !q.Busy.Peek() {
					q.save()
				}
			})
			paste := ui.Button("粘贴").Disabled(q.Busy)
			paste.OnClick(func() { q.paste() })
		})
		return
	}
	ui.Text("位置").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
	ui.Row().Style(s.Gap(8), s.Height(38), s.Padding(0, 4)).Children(func() {
		ui.Icon(icon("folder")).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
		ui.Text(func() string { return q.pathLabel() }).Style(s.Grow(1), s.NoWrap(true), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		choose := ui.Button("选择…").Disabled(q.Busy)
		choose.OnClick(func() { q.chooseLocal() })
	})
}

// pathLabel names the chosen local path, or says none is chosen.
func (q *Quick) pathLabel() string {
	if strings.TrimSpace(q.Draft.Path.Peek()) == "" {
		return "尚未选择" + q.Draft.Type.Peek().String()
	}
	return q.Draft.Path.Peek()
}

// collectionPicker draws one toggle per collection: the resource may
// belong to several, and clicking again removes it.
func (q *Quick) collectionPicker() {
	flat := flattenCollections(q.Choices, nil)
	ui.Text("集合").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
	ui.Show(func() bool { return len(flat) == 0 }, func() {
		ui.Text("还没有集合，将只保存到「全部资源」").Style(s.TextColor(palette.TextFaint), s.FontSize(11))
	})
	ui.Show(func() bool { return len(flat) > 0 }, func() {
		ui.Row().Style(s.Gap(4), s.Wrap(true)).Children(func() {
			for _, collection := range flat {
				collection := collection
				box := ui.Checkbox(q.collectionSignal(collection.ID), collection.Name).Disabled(q.Busy)
				box.OnChange(func() {
					// The box wrote its signal; the draft follows it so the
					// save sees the choice the user just made.
					q.setCollection(collection.ID, q.collectionSignal(collection.ID).Peek())
				})
			}
		})
	})
}

// collectionSignal is one collection's checked state in the picker; the
// resource's whole selection follows it.
func (q *Quick) collectionSignal(id string) *ui.Signal[bool] {
	if q.collectionBoxes == nil {
		q.collectionBoxes = map[string]*ui.Signal[bool]{}
	}
	if sig, ok := q.collectionBoxes[id]; ok {
		return sig
	}
	sig := ui.NewSignal(q.hasCollection(id))
	q.collectionBoxes[id] = sig
	return sig
}

func (q *Quick) hasCollection(id string) bool {
	for _, known := range q.Draft.Collections.Peek() {
		if known == id {
			return true
		}
	}
	return false
}

func (q *Quick) setCollection(id string, member bool) {
	kept := make([]string, 0, len(q.Draft.Collections.Peek())+1)
	for _, known := range q.Draft.Collections.Peek() {
		if known == id {
			continue
		}
		kept = append(kept, known)
	}
	if member {
		kept = append(kept, id)
	}
	q.Draft.Collections.Set(kept)
}

// paste reads the clipboard for the user: the only place in the app that
// does. The design restricts this field to a web address, so text that is
// not an http/https address is reported instead of pasted, rather than
// failing later at save time.
func (q *Quick) paste() {
	q.ensureSignals()
	if q.ReadClipboard == nil {
		return
	}
	text := strings.TrimSpace(q.ReadClipboard())
	if text == "" {
		q.Message.Set("剪贴板中没有文本")
		return
	}
	if !looksLikeAddress(text) {
		q.Message.Set("剪贴板内容不是网址")
		return
	}
	q.Draft.URL.Set(text)
	q.Message.Set("")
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
	q.ensureSignals()
	choose := q.Choose
	if choose == nil || q.Busy.Peek() {
		return
	}
	kind := q.Draft.Type.Peek()
	q.Busy.Set(true)
	publish := q.Publish
	if publish == nil {
		q.Busy.Set(false)
		return
	}
	go func() {
		path, err := choose(kind)
		publish(func() {
			if !q.Alive() {
				return
			}
			q.Busy.Set(false)
			if err != nil {
				q.Message.Set(err.Error())
				return
			}
			if path != "" {
				q.Draft.Path.Set(path)
			}
		})
	}()
}
