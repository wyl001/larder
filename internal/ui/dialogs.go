package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"
	"github.com/wyl001/larder/internal/store"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	dialogTitleStyle = s.Of(s.FontSize(16), s.FontWeight(s.Bold))
	dialogBodyStyle  = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	dialogRowStyle   = s.Of(s.Gap(8), s.Justify(s.End))
	dialogStackStyle = s.Of(s.Gap(10))
	quickPickStyle   = s.Of(s.Padding(3, 8), s.Radius(7), s.Gap(4), s.Background(palette.Chip), s.Hover(s.Background(s.Palette.SurfaceHover)))
	quickPickOnStyle = s.Of(quickPickStyle, s.Background(palette.AccentSoft), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.45)))
	formHintStyle    = s.Of(s.FontSize(11), s.TextColor(palette.TextFaint))
)

func (a *App) dialogs() {
	a.urlDialog()
	a.dataDialog()
	a.editDialog()
	a.collectionDialog()
	a.tagDialog()
	a.assignDialog()
	a.tagDialogForResource()
	a.batchTagDialog()
	a.batchCollectionDialog()
	a.moveCollectionDialog()
	a.purgeAlert()
	a.emptyTrashAlert()
}

// purgeAlert is the explicit confirmation before one record leaves the library
// for good. Escape and Cancel both leave it in the recycle bin.
func (a *App) purgeAlert() {
	message := "这条收藏将从收藏库中永久删除，不能撤销。"
	if a.PurgeName != "" {
		message = "「" + a.PurgeName + "」将从收藏库中永久删除，不能撤销。"
	}
	message += "\n\n原始文件不会被删除或修改。"
	ui.AlertDialog(a.Purging, "永久删除这条收藏？", message,
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "永久删除", Destructive: true, OnClick: func() {
			a.purge()
		}},
	)
}

// emptyTrashAlert is the explicit confirmation before the whole recycle bin
// is emptied.
func (a *App) emptyTrashAlert() {
	message := "回收站中的收藏将被永久删除，不能撤销。原始文件不会被删除或修改。"
	ui.AlertDialog(a.EmptyingTrash, "清空回收站？", message,
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "清空", Destructive: true, OnClick: func() {
			a.emptyTrash()
		}},
	)
}

func (a *App) urlDialog() {
	ui.Dialog(a.AddingURL, func(panel ui.Element) {
		panel.Label("添加" + a.urlKind().String())
		ui.Text("添加" + a.urlKind().String()).Style(dialogTitleStyle)
		url := ui.TextInput(a.URLDraft)
		url.OnSubmit(func() { a.saveURL() })
		url.Placeholder("https://example.com").Label("网址").AutoFocus()
		ui.Show(func() bool { return a.URLMessage.Get() != "" }, func() {
			ui.Text(a.URLMessage).Style(dialogBodyStyle)
		})
		ui.Row().Style(dialogRowStyle).Children(func() {
			ui.Button("取消").OnClick(func() {
				a.AddingURL.Set(false)
			})
			ui.PrimaryButton("保存").OnClick(func() {
				a.saveURL()
			})
		})
	})
}

// urlKind is the web type the address dialog is saving. A zero value (an old
// caller, or a test that opens the dialog directly) means a plain address.
func (a *App) urlKind() domain.Type {
	if a.URLType == domain.TypeGitRepo {
		return domain.TypeGitRepo
	}
	return domain.TypeURL
}

func (a *App) editDialog() {
	ui.Dialog(a.Editing, func(panel ui.Element) {
		panel.Label("编辑收藏")
		ui.Text("编辑收藏").Style(dialogTitleStyle)
		ui.TextInput(a.EditName).Label("名称").AutoFocus()
		ui.TextArea(a.EditNote).Lines(2, 6).Label("备注")
		ui.Row().Style(dialogRowStyle).Children(func() {
			ui.Button("取消").OnClick(func() {
				a.Editing.Set(false)
			})
			ui.PrimaryButton("保存").OnClick(func() {
				a.edit()
			})
		})
	})
}

func (a *App) collectionDialog() {
	ui.Dialog(a.EditingCollection, func(panel ui.Element) {
		title := "新建集合"
		if a.RenamingCollection {
			title = "重命名集合"
		}
		panel.Label(title)
		ui.Text(title).Style(dialogTitleStyle)
		name := ui.TextInput(a.CollectionName)
		name.OnSubmit(func() { a.saveCollection() })
		name.Label("名称").AutoFocus()
		ui.Text("父集合：" + a.parentLabel()).Style(dialogBodyStyle)
		ui.Row().Style(dialogRowStyle).Children(func() {
			ui.Button("取消").OnClick(func() {
				a.EditingCollection.Set(false)
			})
			ui.PrimaryButton("保存").OnClick(func() {
				a.saveCollection()
			})
		})
	})
}

// parentLabel names the collection the new one will go under, or the root.
func (a *App) parentLabel() string {
	if a.CollectionParent == "" {
		return "根（不放入任何集合）"
	}
	for _, node := range flattenCollections(a.Collections, nil) {
		if node.ID == a.CollectionParent {
			return node.Name
		}
	}
	return "根（原集合已不存在）"
}

func flattenCollections(nodes []*service.CollectionNode, out []domain.Collection) []domain.Collection {
	for _, node := range nodes {
		out = append(out, node.Collection)
		out = flattenCollections(node.Children, out)
	}
	return out
}

func (a *App) saveCollection() {
	name := strings.TrimSpace(a.CollectionName.Peek())
	if name == "" {
		a.Notice.Set("集合名称不能为空")
		return
	}
	library, parent, target := a.Library, a.CollectionParent, a.CollectionTarget
	renaming := a.RenamingCollection
	var tooDeep bool
	if a.start(Task{Label: "保存集合", Run: func(ctx context.Context) error {
		if !renaming {
			_, err := library.CreateCollection(ctx, parent, name)
			return err
		}
		err := library.RenameCollection(ctx, target, name)
		if errors.Is(err, store.ErrAncestryTooDeep) {
			// The rename itself is safe, but the rule that keeps the tree
			// acyclic refuses to run on a chain this deep, so the name is
			// left alone and the user is told how to fix the tree.
			tooDeep = true
			return nil
		}
		return err
	}, After: func() {
		if tooDeep {
			a.Notice.Set("集合层级过深，改名可能破坏环检测，请先用「移动集合」调整层级")
		}
	}}) {
		a.EditingCollection.Set(false)
	}
}

// openNewTag opens the tag dialog for a new tag, from the section's + button
// or its menu.
func (a *App) openNewTag() {
	a.TagTarget = ""
	a.RenamingTag.Set(true)
}

func (a *App) tagDialog() {
	ui.Dialog(a.RenamingTag, func(panel ui.Element) {
		title := "新建标签"
		if a.TagTarget != "" {
			title = "重命名标签"
		}
		panel.Label(title)
		ui.Text(title).Style(dialogTitleStyle)
		name := ui.TextInput(a.TagName)
		name.OnSubmit(func() { a.saveTag() })
		name.Label("名称").AutoFocus()
		ui.Row().Style(dialogRowStyle).Children(func() {
			ui.Button("取消").OnClick(func() {
				a.RenamingTag.Set(false)
			})
			ui.PrimaryButton("保存").OnClick(func() {
				a.saveTag()
			})
		})
	})
}

func (a *App) saveTag() {
	name := strings.TrimSpace(a.TagName.Peek())
	if name == "" {
		a.Notice.Set("标签名称不能为空")
		return
	}
	library, target := a.Library, a.TagTarget
	if a.start(Task{Label: "保存标签", Run: func(ctx context.Context) error {
		if target != "" {
			return library.RenameTag(ctx, target, name)
		}
		_, _, err := library.CreateTag(ctx, name)
		return err
	}}) {
		a.RenamingTag.Set(false)
	}
}

// assignDialog assigns the selected resource to a collection: each row adds
// or removes that single membership, so a mistaken click is undone by
// clicking again.
func (a *App) assignDialog() {
	ui.Dialog(a.AssigningCollections, func(panel ui.Element) {
		panel.Label("分配集合")
		ui.Text("分配集合").Style(dialogTitleStyle)
		flat := flattenCollections(a.Collections, nil)
		ui.Show(func() bool { return len(flat) == 0 }, func() {
			ui.Text("还没有集合，先在左侧新建一个").Style(dialogBodyStyle)
		})
		ui.Column().Style(s.Gap(2)).Children(func() {
			for _, collection := range flat {
				collection := collection
				member := a.inCollection(collection.ID)
				label := "加入 " + collection.Name
				if member {
					label = "移出 " + collection.Name
				}
				ui.Button(label).Disabled(a.Busy).OnClick(func() {
					a.toggleCollection(collection.ID, !member)
				})
			}
		})
		ui.Row().Style(dialogRowStyle).Children(func() {
			ui.Button("关闭").OnClick(func() {
				a.AssigningCollections.Set(false)
			})
		})
	})
}

func (a *App) inCollection(id string) bool {
	for _, collection := range a.DetailCollections {
		if collection.ID == id {
			return true
		}
	}
	return false
}

func (a *App) toggleCollection(id string, add bool) {
	resourceID := a.chosenID()
	if resourceID == "" {
		return
	}
	library := a.Library
	current := make([]string, 0, len(a.DetailCollections)+1)
	for _, collection := range a.DetailCollections {
		// Drop the target either way: adding appends it back below, removing
		// leaves it out.
		if collection.ID == id {
			continue
		}
		current = append(current, collection.ID)
	}
	if add {
		current = append(current, id)
	}
	a.start(Task{Label: "更新所属集合", Run: func(ctx context.Context) error {
		return library.SetResourceCollections(ctx, resourceID, current)
	}})
}

// renameTag opens the rename dialog for a tag chosen in the navigation.
func (a *App) renameTag(tag domain.Tag) {
	a.TagTarget = tag.ID
	a.TagName.Set(tag.Name)
	a.RenamingTag.Set(true)
}

// OpenRenameCollection opens the rename dialog for a collection.
func (a *App) OpenRenameCollection(collection domain.Collection) {
	a.RenamingCollection, a.CollectionTarget = true, collection.ID
	a.CollectionName.Set(collection.Name)
	a.EditingCollection.Set(true)
}

// tagDialogForResource edits a resource's tags. The token field suggests the
// tags that already exist as the user types and accepts a new name on Enter;
// below it every existing tag is one click away, which is the quickest path
// when its name is not worth typing again. The service creates any name that
// does not exist yet.
func (a *App) tagDialogForResource() {
	ui.Dialog(a.AssigningTags, func(panel ui.Element) {
		panel.Label("分配标签")
		// The width is fixed so that a long tag list wraps inside the dialog
		// instead of widening it toward the window's edge.
		ui.Column().Style(s.Of(dialogStackStyle, s.Width(420))).Children(func() {
			ui.Text("分配标签").Style(dialogTitleStyle)
			ui.TokenField(a.TagDraft, a.bound(a.tagSuggestions)).
				Placeholder("输入新标签，回车添加").Query(a.TagQuery).Label("标签").
				AutoFocus()
			ui.Text("点击已有标签快速添加或移除；输入新名称会创建标签；留空则清除全部标签").
				Style(dialogBodyStyle)
			a.quickTagPicks()
			ui.Row().Style(dialogRowStyle).Children(func() {
				ui.Button("取消").OnClick(func() {
					a.AssigningTags.Set(false)
				})
				ui.PrimaryButton("保存").OnClick(func() {
					a.saveResourceTags()
				})
			})
		})
	})
}

// quickTagPicks lists the existing tags as toggles, so assigning or removing
// one needs no typing. The label names the action rather than the state, so
// the click that changes it is what assistive technology announces.
func (a *App) quickTagPicks() {
	ui.Show(func() bool { return len(a.Tags) == 0 }, func() {
		ui.Text("还没有标签，输入名称即可新建").Style(formHintStyle)
	})
	ui.Show(func() bool { return len(a.Tags) > 0 }, func() {
		ui.Text("已有标签").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
		ui.ScrollView().Style(s.MaxHeight(120)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
				ui.For(
					tracked(a, func() []domain.Tag { return a.Tags }),
					func(tag domain.Tag) string { return tag.ID },
					func(tag domain.Tag) { a.quickTagPick(tag) },
				)
			})
		})
	})
}

// quickTagPick is one existing tag as a toggle. It reads the draft itself, so
// choosing one repaints that pick alone.
func (a *App) quickTagPick(tag domain.Tag) {
	selected := func() bool { return slices.Contains(a.TagDraft.Get(), tag.Name) }
	b := ui.ButtonBase().Style(dynamicAttr(func() s.Attr {
		if selected() {
			return quickPickOnStyle
		}
		return quickPickStyle
	}))
	b.Label(func() string {
		if selected() {
			return "移除标签 " + tag.Name
		}
		return "添加标签 " + tag.Name
	})
	b.Children(func() {
		ui.Show(selected, func() {
			ui.Icon(icon("check")).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.Accent))
		})
		ui.Text(tag.Name).Style(
			s.FontSize(11), s.NoWrap(true),
			s.TextColor(func() s.Color {
				if selected() {
					return s.Palette.Accent
				}
				return s.Palette.TextMuted
			}),
		)
	})
	b.OnClick(func() {
		a.toggleTagDraft(tag.Name)
	})
}

// toggleTagDraft adds or removes one existing tag in the dialog's selection.
func (a *App) toggleTagDraft(name string) {
	draft := slices.Clone(a.TagDraft.Peek())
	if at := slices.Index(draft, name); at >= 0 {
		draft = slices.Delete(draft, at, at+1)
	} else {
		draft = append(draft, name)
	}
	a.TagDraft.Set(draft)
}

// tagSuggestions is what the token field offers while the user types: the
// existing tags whose names start with the text, before those containing it.
// Query makes the field show suggestions exactly as given, so the narrowing
// happens here rather than in the field.
func (a *App) tagSuggestions() []string {
	var starts, contains []string
	q := strings.ToLower(strings.TrimSpace(a.TagQuery.Get()))
	for _, tag := range a.Tags {
		switch l := strings.ToLower(tag.Name); {
		case q == "" || strings.HasPrefix(l, q):
			starts = append(starts, tag.Name)
		case strings.Contains(l, q):
			contains = append(contains, tag.Name)
		}
	}
	if q == "" {
		return starts
	}
	return append(starts, contains...)
}

func (a *App) saveResourceTags() {
	resourceID, library := a.chosenID(), a.Library
	// Save what is selected plus a name typed but not yet turned into a tag,
	// so leaving the field with Enter to do does not discard it. The service
	// trims and deduplicates, which also covers an unfinished name that is
	// already selected.
	names := slices.Clone(a.TagDraft.Peek())
	if pending := strings.TrimSpace(a.TagQuery.Peek()); pending != "" {
		names = append(names, pending)
	}
	if a.start(Task{Label: "更新标签", Run: func(ctx context.Context) error {
		_, err := library.SetResourceTags(ctx, resourceID, names)
		return err
	}}) {
		a.AssigningTags.Set(false)
		a.TagDraft.Set(nil)
		a.TagQuery.Set("")
	}
}

// moveCollectionDialog reparents a collection. The service refuses a cycle,
// and the refusal is shown in the dialog so the user can pick another parent.
func (a *App) moveCollectionDialog() {
	ui.Dialog(a.MovingCollection, func(panel ui.Element) {
		panel.Label("移动集合")
		ui.Text("移动集合").Style(dialogTitleStyle)
		ui.Text("把「" + a.collectionName(a.MoveTarget) + "」移动到：").Style(s.FontSize(12))
		ui.Show(func() bool { return a.MoveMessage.Get() != "" }, func() {
			ui.Text(a.MoveMessage).Style(dialogBodyStyle)
		})
		ui.Column().Style(s.Gap(2)).Children(func() {
			ui.Button("根（不放入任何集合）").Disabled(a.Busy).OnClick(func() {
				a.moveCollectionTo("")
			})
			for _, collection := range a.moveCandidates() {
				collection := collection
				ui.Button(collection.Name).Disabled(a.Busy).OnClick(func() {
					a.moveCollectionTo(collection.ID)
				})
			}
		})
		ui.Row().Style(dialogRowStyle).Children(func() {
			ui.Button("关闭").OnClick(func() {
				a.MovingCollection.Set(false)
			})
		})
	})
}

// moveCandidates lists the collections a move may target: everything except
// the collection itself and its descendants, which the service would refuse
// anyway and which clutter the dialog.
func (a *App) moveCandidates() []domain.Collection {
	flat := flattenCollections(a.Collections, nil)
	blocked := map[string]bool{a.MoveTarget: true}
	// Descendants of the collection being moved are not valid targets.
	var walk func(nodes []*service.CollectionNode, inside bool)
	walk = func(nodes []*service.CollectionNode, inside bool) {
		for _, node := range nodes {
			block := inside || node.Collection.ID == a.MoveTarget
			if block {
				blocked[node.Collection.ID] = true
			}
			walk(node.Children, block)
		}
	}
	walk(a.Collections, false)

	out := make([]domain.Collection, 0, len(flat))
	for _, collection := range flat {
		if blocked[collection.ID] {
			continue
		}
		out = append(out, collection)
	}
	return out
}

func (a *App) collectionName(id string) string {
	for _, collection := range flattenCollections(a.Collections, nil) {
		if collection.ID == id {
			return collection.Name
		}
	}
	return "该集合"
}

func (a *App) moveCollectionTo(parentID string) {
	id, library := a.MoveTarget, a.Library
	var tooDeep bool
	if a.start(Task{Label: "移动集合", Run: func(ctx context.Context) error {
		err := library.MoveCollection(ctx, id, parentID)
		if errors.Is(err, store.ErrAncestryTooDeep) {
			// Without a complete ancestor chain a cycle could not be
			// detected, so the move is refused rather than guessed.
			tooDeep = true
			return nil
		}
		return err
	}, After: func() {
		if tooDeep {
			a.MoveMessage.Set("集合层级过深，无法安全移动：请先把部分子集合移到更浅的位置")
		}
	}}) {
		if !tooDeep {
			a.MovingCollection.Set(false)
		}
	}
}

// batchTagDialog adds tags to every selected record. It uses the same token
// field and quick picks as the single-record dialog, but its Save writes the
// whole selection and never removes a tag a record already had.
func (a *App) batchTagDialog() {
	ui.Dialog(a.BatchAssigningTags, func(panel ui.Element) {
		panel.Label("批量分配标签")
		ui.Column().Style(s.Of(dialogStackStyle, s.Width(420))).Children(func() {
			ui.Text("批量分配标签").Style(dialogTitleStyle)
			ui.Text(a.bound(func() string {
				return fmt.Sprintf("将添加到已选的 %d 条收藏，不会移除它们已有的标签。", a.Selected.Len())
			})).Style(dialogBodyStyle)
			field := ui.TokenField(a.TagDraft, a.bound(a.tagSuggestions)).
				Placeholder("输入新标签，回车添加").Query(a.TagQuery)
			field.Label("批量标签")
			field.AutoFocus()
			a.quickTagPicks()
			ui.Row().Style(dialogRowStyle).Children(func() {
				ui.Button("取消").OnClick(func() {
					a.BatchAssigningTags.Set(false)
				})
				ui.PrimaryButton("保存").OnClick(func() {
					a.saveBatchTags()
				})
			})
		})
	})
}

// batchCollectionDialog adds collections to every selected record.
func (a *App) batchCollectionDialog() {
	ui.Dialog(a.BatchAssigningCollections, func(panel ui.Element) {
		panel.Label("批量分配集合")
		ui.Column().Style(s.Of(dialogStackStyle, s.Width(420))).Children(func() {
			ui.Text("批量分配集合").Style(dialogTitleStyle)
			ui.Text(a.bound(func() string {
				return fmt.Sprintf("将把所选集合加入已选的 %d 条收藏，不会移除它们已有的集合。", a.Selected.Len())
			})).Style(dialogBodyStyle)
			flat := flattenCollections(a.Collections, nil)
			ui.Show(func() bool { return len(flat) == 0 }, func() {
				ui.Text("还没有集合，先在左侧新建一个").Style(dialogBodyStyle)
			})
			ui.ScrollView().Style(s.MaxHeight(220)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					for _, collection := range flat {
						collection := collection
						selected := func() bool { return a.batchCollectionSelected(collection.ID) }
						b := ui.ButtonBase().Style(dynamicAttr(func() s.Attr {
							base := s.Of(s.Padding(7, 10), s.Radius(8), s.Width(s.Fill), s.Gap(8), s.Align(s.Center))
							if selected() {
								return s.Of(base, s.Background(palette.AccentSoft), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.45)))
							}
							return s.Of(base, s.BorderWidth(1), s.BorderColor(s.Palette.Border))
						}))
						b.Label(collection.Name)
						b.Children(func() {
							ui.Show(selected, func() {
								ui.Icon(icon("check")).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.Accent))
							})
							ui.Text(collection.Name).Style(s.FontSize(12), s.NoWrap(true))
						})
						b.OnClick(func() { a.toggleBatchCollection(collection.ID) })
					}
				})
			})
			ui.Row().Style(dialogRowStyle).Children(func() {
				ui.Button("取消").OnClick(func() {
					a.BatchAssigningCollections.Set(false)
				})
				ui.PrimaryButton("保存").OnClick(func() {
					a.saveBatchCollections()
				})
			})
		})
	})
}

// batchCollectionSelected follows the batch collection draft while the dialog
// is open, so a row shows its chosen state as the user toggles it.
func (a *App) batchCollectionSelected(id string) bool {
	return slices.Contains(a.BatchCollectionDraft.Get(), id)
}
