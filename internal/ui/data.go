package ui

import (
	"context"
	"log"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"

	"github.com/egoist/mygo/ui"
)

// BackfillSearchText rebuilds the search text of rows that predate it. It runs
// once when the library opens, off the main thread, and only if there is work
// to do: a normal launch finds nothing to rewrite and starts no task.
func (a *App) BackfillSearchText() {
	library := a.Library
	if library == nil || a.Publish == nil {
		return
	}
	ctx := a.Context
	go func() {
		rewritten, err := library.BackfillSearchText(ctx)
		if err != nil || rewritten == 0 {
			if err != nil {
				log.Printf("重建搜索文本失败：%v", err)
			}
			return
		}
		a.Post(func() {
			if !a.Alive() {
				return
			}
			// The rows' search text changed, so the page shown may now match
			// a query it did not match before; read it again.
			a.reload()
		})
	}()
}

// addMenu draws the single "添加" menu button. Every kind of resource the app
// can keep is one item: the user says which kind they mean, so a .png saved as
// a plain file stays a file, and an address saved as a repository stays a
// repository. Requirement 01 lists all six, and a menu keeps the toolbar from
// growing a button per kind.
func (a *App) addMenu(c *ui.Context) {
	ui.PopoverMenuButton(c, "添加", a.buildAddMenu)
}

// buildAddMenu is the one resource menu used by the toolbar and the empty
// state, so both offer exactly the six kinds the service accepts.
func (a *App) buildAddMenu(m *ui.Menu) {
	if m.Item("文件…").Disabled(a.Busy).Chosen() {
		a.addLocal(domain.TypeFile)
	}
	if m.Item("文件夹…").Disabled(a.Busy).Chosen() {
		a.addLocal(domain.TypeFolder)
	}
	if m.Item("图片…").Disabled(a.Busy).Chosen() {
		a.addLocal(domain.TypeImage)
	}
	if m.Item("视频…").Disabled(a.Busy).Chosen() {
		a.addLocal(domain.TypeVideo)
	}
	m.Separator()
	if m.Item("网址…").Disabled(a.Busy).Chosen() {
		a.openURLDialog(domain.TypeURL)
	}
	if m.Item("Git 仓库…").Disabled(a.Busy).Chosen() {
		a.openURLDialog(domain.TypeGitRepo)
	}
}

// openURLDialog starts the address dialog for one web type. Both share the
// same field and validation; only the type saved differs.
func (a *App) openURLDialog(kind domain.Type) {
	a.URLType = kind
	a.URLDraft, a.URLMessage = "", ""
	a.AddingURL = true
}

// addLocal asks for a path of kind and saves it. The dialog runs in the task's
// worker, because it blocks its caller; a canceled dialog writes nothing.
func (a *App) addLocal(kind domain.Type) {
	library, choose := a.Library, a.Choose
	if choose == nil || library == nil {
		return
	}
	a.start(Task{Label: "添加" + kind.String(), Run: func(ctx context.Context) error {
		path, err := choose(kind)
		if err != nil {
			return err
		}
		if path == "" {
			return nil
		}
		result, err := library.Save(ctx, service.Draft{Type: kind, Path: path})
		if err != nil {
			return err
		}
		a.rememberSave(result)
		return nil
	}})
}

// dataDialog is the data management panel: backup, restore, and the two export
// formats. Restoring replaces the library, so it asks in an alert before it
// starts; a backup or an export only writes a file the user chose.
func (a *App) dataDialog(c *ui.Context) {
	ui.Modal(c, &a.ManagingData, func() {
		ui.Text(c, "数据管理").FontSize(16).Bold()
		ui.Text(c, "备份包含收藏、集合、标签与它们的归属，不含原始文件。").TextColor(c.Theme().TextMuted).FontSize(12)
		if a.DataMessage != "" {
			ui.Text(c, a.DataMessage).FontSize(12)
		}
		ui.Row(c).Gap(8).Wrap().Children(func() {
			if ui.Button(c, "备份到文件…").Disabled(a.Busy).Clicked() {
				a.backupLibrary()
			}
			if ui.Button(c, "从备份恢复…").Disabled(a.Busy).Clicked() {
				a.askRestore()
			}
		})
		ui.Row(c).Gap(8).Wrap().Children(func() {
			if ui.Button(c, "导出 JSON…").Disabled(a.Busy).Clicked() {
				a.exportLibrary(service.ExportJSONSuffix)
			}
			if ui.Button(c, "导出 CSV…").Disabled(a.Busy).Clicked() {
				a.exportLibrary(service.ExportCSVSuffix)
			}
		})
		ui.Text(c, "恢复会替换整个收藏库，现有收藏不会保留；JSON 与 CSV 只导出，不提供导入。").TextColor(c.Theme().TextMuted).FontSize(12)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "关闭").Clicked() {
				a.ManagingData = false
			}
		})
	})
	a.restoreAlert(c)
}

// restoreAlert asks before the library is replaced. Escape and Cancel both
// leave the library untouched; the confirm button is worded with the effect
// rather than "OK", because it cannot be undone.
func (a *App) restoreAlert(c *ui.Context) {
	open := a.Restoring
	message := "当前收藏库将被备份内容替换，现有收藏、集合与标签不会保留。此操作不能撤销。"
	if a.RestoreBackup != "" {
		message += "\n\n备份文件：" + a.RestoreBackup
	}
	switch ui.AlertDialog(c, &open, "用备份替换当前收藏库？", message, "取消", "替换") {
	case 0:
		a.Restoring, a.RestoreBackup = false, ""
	case 1:
		a.beginRestore()
	}
	a.Restoring = open
}

// askRestore picks the backup file, then opens the confirmation for it.
func (a *App) askRestore() {
	choose := a.ChooseBackup
	if choose == nil {
		a.DataMessage = "当前环境不能选择备份文件"
		return
	}
	library := a.Library
	if library == nil {
		return
	}
	var picked string
	a.start(Task{Label: "选择备份", Run: func(ctx context.Context) error {
		path, err := choose()
		if err != nil {
			return err
		}
		picked = path
		return nil
	}, After: func() {
		// After runs on the main thread with the other published state; the
		// worker only read the dialog's answer.
		a.pickRestore(picked)
	}})
}

// pickRestore runs on the main thread with the chosen path (or none).
func (a *App) pickRestore(path string) {
	if path == "" {
		return
	}
	a.RestoreBackup = path
	a.Restoring = true
}

// beginRestore runs the restore in the background. On success the window
// forgets the query and the chosen record, because they describe a library
// that no longer exists, and reloads everything from the restored one.
func (a *App) beginRestore() {
	path, library := a.RestoreBackup, a.Library
	if path == "" || library == nil {
		return
	}
	var taskErr error
	a.Maintaining = "正在恢复收藏库"
	ok := a.start(Task{Label: "恢复收藏库", Run: func(ctx context.Context) error {
		taskErr = library.Restore(ctx, path)
		return taskErr
	}, After: func() {
		a.resetToEmptyQuery()
		a.DataMessage = "已从备份恢复收藏库"
		a.ManagingData = true
	}, Finally: func() {
		a.Maintaining = ""
		if taskErr != nil {
			// The failure notice belongs in the dialog, which is what the user
			// is looking at; the list's notice would be behind the modal.
			a.DataMessage = "恢复失败：" + taskErr.Error()
			a.ManagingData = true
		}
	}})
	if ok {
		a.Restoring, a.RestoreBackup = false, ""
	}
}

// resetToEmptyQuery clears what described the library that was just replaced.
func (a *App) resetToEmptyQuery() {
	a.Query = domain.Query{}
	a.Keyword, a.appliedKeyword, a.lastKeyword = "", "", ""
	a.shownKeyword = ""
	a.Chosen, a.Detail, a.DetailCollections, a.DetailTags = "", nil, nil, nil
	a.chosenRow = -1
	a.chosenGrid = -1
	a.List.Selected = nil
	a.Grid.Selected = nil
	a.EditTarget = ""
	a.Thumbs.reset()
	a.Items = nil
	a.Next, a.More = nil, false
	a.Open = nil
}

// backupLibrary asks for a target and writes the backup in the background.
func (a *App) backupLibrary() {
	choose, library := a.ChooseSave, a.Library
	if choose == nil || library == nil {
		a.DataMessage = "当前环境不能保存备份"
		return
	}
	var target string
	var taskErr error
	a.Maintaining = "正在备份收藏库"
	a.start(Task{Label: "备份收藏库", Run: func(ctx context.Context) error {
		path, err := choose(service.DefaultBackupName(library.Now()))
		if err != nil {
			taskErr = err
			return err
		}
		target = path
		if path == "" {
			return nil
		}
		taskErr = library.Backup(ctx, path)
		return taskErr
	}, After: func() {
		if target != "" {
			a.DataMessage = "已备份到 " + target
			a.ManagingData = true
		}
	}, Finally: func() {
		a.Maintaining = ""
		if taskErr != nil {
			a.DataMessage = "备份失败：" + taskErr.Error()
			a.ManagingData = true
		}
	}})
}

// exportLibrary writes one of the two export formats.
func (a *App) exportLibrary(suffix string) {
	choose, library := a.ChooseSave, a.Library
	if choose == nil || library == nil {
		a.DataMessage = "当前环境不能保存导出文件"
		return
	}
	var target string
	var taskErr error
	a.Maintaining = "正在导出收藏库"
	a.start(Task{Label: "导出收藏库", Run: func(ctx context.Context) error {
		path, err := choose(service.DefaultExportName(library.Now(), suffix))
		if err != nil {
			taskErr = err
			return err
		}
		target = path
		if path == "" {
			return nil
		}
		if suffix == service.ExportCSVSuffix {
			taskErr = library.ExportCSV(ctx, path)
		} else {
			taskErr = library.ExportJSON(ctx, path)
		}
		return taskErr
	}, After: func() {
		if target != "" {
			a.DataMessage = "已导出到 " + target
			a.ManagingData = true
		}
	}, Finally: func() {
		a.Maintaining = ""
		if taskErr != nil {
			a.DataMessage = "导出失败：" + taskErr.Error()
			a.ManagingData = true
		}
	}})
}
