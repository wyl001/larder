package ui

import (
	"context"
	"errors"
	"strings"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"
	"github.com/wyl001/larder/internal/store"

	"github.com/egoist/mygo/ui"
)

func (a *App) dialogs(c *ui.Context) {
	a.urlDialog(c)
	a.dataDialog(c)
	a.editDialog(c)
	a.collectionDialog(c)
	a.tagDialog(c)
	a.assignDialog(c)
	a.tagDialogForResource(c)
	a.moveCollectionDialog(c)
}

func (a *App) urlDialog(c *ui.Context) {
	ui.Modal(c, &a.AddingURL, func() {
		ui.Text(c, "添加"+a.urlKind().String()).Bold()
		submitted := ui.TextInput(c, &a.URLDraft).Label("网址").Placeholder("https://example.com").AutoFocus().Submitted()
		if a.URLMessage != "" {
			ui.Text(c, a.URLMessage).TextColor(c.Theme().TextMuted)
		}
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "取消").Clicked() {
				a.AddingURL = false
			}
			if save := ui.PrimaryButton(c, "保存").Clicked(); save || submitted {
				a.saveURL()
			}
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

func (a *App) editDialog(c *ui.Context) {
	ui.Modal(c, &a.Editing, func() {
		ui.Text(c, "编辑收藏").Bold()
		ui.TextInput(c, &a.EditName).Label("名称").AutoFocus()
		ui.TextArea(c, &a.EditNote).Label("备注").Lines(2, 6)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "取消").Clicked() {
				a.Editing = false
			}
			if ui.PrimaryButton(c, "保存").Clicked() {
				a.edit()
			}
		})
	})
}

func (a *App) collectionDialog(c *ui.Context) {
	ui.Modal(c, &a.EditingCollection, func() {
		title := "新建集合"
		if a.RenamingCollection {
			title = "重命名集合"
		}
		ui.Text(c, title).Bold()
		submitted := ui.TextInput(c, &a.CollectionName).Label("名称").AutoFocus().Submitted()
		ui.Text(c, "父集合："+a.parentLabel()).TextColor(c.Theme().TextMuted).FontSize(12)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "取消").Clicked() {
				a.EditingCollection = false
			}
			if save := ui.PrimaryButton(c, "保存").Clicked(); save || submitted {
				a.saveCollection()
			}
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
	name := strings.TrimSpace(a.CollectionName)
	if name == "" {
		a.Notice = "集合名称不能为空"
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
			a.Notice = "集合层级过深，改名可能破坏环检测，请先用「移动集合」调整层级"
		}
	}}) {
		a.EditingCollection = false
	}
}

func (a *App) tagDialog(c *ui.Context) {
	ui.Modal(c, &a.RenamingTag, func() {
		title := "新建标签"
		if a.TagTarget != "" {
			title = "重命名标签"
		}
		ui.Text(c, title).Bold()
		submitted := ui.TextInput(c, &a.TagName).Label("名称").AutoFocus().Submitted()
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "取消").Clicked() {
				a.RenamingTag = false
			}
			if save := ui.PrimaryButton(c, "保存").Clicked(); save || submitted {
				a.saveTag()
			}
		})
	})
}

func (a *App) saveTag() {
	name := strings.TrimSpace(a.TagName)
	if name == "" {
		a.Notice = "标签名称不能为空"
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
		a.RenamingTag = false
	}
}

// assignDialog assigns the selected resource to a collection: each row adds
// or removes that single membership, so a mistaken click is undone by
// clicking again.
func (a *App) assignDialog(c *ui.Context) {
	ui.Modal(c, &a.AssigningCollections, func() {
		ui.Text(c, "分配集合").Bold()
		flat := flattenCollections(a.Collections, nil)
		if len(flat) == 0 {
			ui.Text(c, "还没有集合，先在左侧新建一个").TextColor(c.Theme().TextMuted)
		}
		ui.Column(c).Gap(2).Children(func() {
			for _, collection := range flat {
				member := a.inCollection(collection.ID)
				box := "加入 " + collection.Name
				if member {
					box = "移出 " + collection.Name
				}
				if ui.Button(c, box).Disabled(a.Busy).Clicked() {
					a.toggleCollection(collection.ID, !member)
				}
			}
		})
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "关闭").Clicked() {
				a.AssigningCollections = false
			}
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

// RenamingTag opens the rename dialog for a tag chosen in the navigation.
func (a *App) renameTag(tag domain.Tag) {
	a.TagTarget, a.TagName = tag.ID, tag.Name
	a.RenamingTag = true
}

// OpenRenameCollection opens the rename dialog for a collection.
func (a *App) OpenRenameCollection(collection domain.Collection) {
	a.RenamingCollection, a.CollectionTarget = true, collection.ID
	a.CollectionName = collection.Name
	a.EditingCollection = true
}

// tagDialogForResource edits a resource's tags as space-separated names. The
// service creates any name that does not exist yet, so a new label can be
// typed here instead of being created in the navigation first.
func (a *App) tagDialogForResource(c *ui.Context) {
	ui.Modal(c, &a.AssigningTags, func() {
		ui.Text(c, "分配标签").Bold()
		submitted := ui.TextInput(c, &a.TagDraft).Label("标签（用空格分隔）").AutoFocus().Submitted()
		ui.Text(c, "输入新名称会创建标签；留空则清除全部标签").TextColor(c.Theme().TextMuted).FontSize(12)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "取消").Clicked() {
				a.AssigningTags = false
			}
			if save := ui.PrimaryButton(c, "保存").Clicked(); save || submitted {
				a.saveResourceTags()
			}
		})
	})
}

func (a *App) saveResourceTags() {
	resourceID, names := a.chosenID(), strings.Fields(a.TagDraft)
	library := a.Library
	if a.start(Task{Label: "更新标签", Run: func(ctx context.Context) error {
		_, err := library.SetResourceTags(ctx, resourceID, names)
		return err
	}}) {
		a.AssigningTags = false
	}
}

// moveCollectionDialog reparents a collection. The service refuses a cycle,
// and the refusal is shown in the dialog so the user can pick another parent.
func (a *App) moveCollectionDialog(c *ui.Context) {
	ui.Modal(c, &a.MovingCollection, func() {
		ui.Text(c, "移动集合").Bold()
		ui.Text(c, "把「"+a.collectionName(a.MoveTarget)+"」移动到：").FontSize(12)
		if a.MoveMessage != "" {
			ui.Text(c, a.MoveMessage).TextColor(c.Theme().TextMuted).FontSize(12)
		}
		ui.Column(c).Gap(2).Children(func() {
			if ui.Button(c, "根（不放入任何集合）").Disabled(a.Busy).Clicked() {
				a.moveCollectionTo("")
			}
			for _, collection := range a.moveCandidates() {
				if ui.Button(c, collection.Name).Disabled(a.Busy).Clicked() {
					a.moveCollectionTo(collection.ID)
				}
			}
		})
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "关闭").Clicked() {
				a.MovingCollection = false
			}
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
			a.MoveMessage = "集合层级过深，无法安全移动：请先把部分子集合移到更浅的位置"
		}
	}}) {
		if !tooDeep {
			a.MovingCollection = false
		}
	}
}
