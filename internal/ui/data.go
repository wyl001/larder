package ui

import (
	"context"
	"log"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"

	s "github.com/egoist/mygo/style"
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
func (a *App) addMenu() {
	ui.PopoverMenuButton("添加", a.buildAddMenu)
}

// buildAddMenu is the one resource menu used by the toolbar and the empty
// state, so both offer exactly the six kinds the service accepts.
func (a *App) buildAddMenu(m *ui.Menu) {
	m.Item("文件…").Disabled(a.Busy.Peek()).OnClick(func() {
		a.addLocal(domain.TypeFile)
	})
	m.Item("文件夹…").Disabled(a.Busy.Peek()).OnClick(func() {
		a.addLocal(domain.TypeFolder)
	})
	m.Item("图片…").Disabled(a.Busy.Peek()).OnClick(func() {
		a.addLocal(domain.TypeImage)
	})
	m.Item("视频…").Disabled(a.Busy.Peek()).OnClick(func() {
		a.addLocal(domain.TypeVideo)
	})
	m.Separator()
	m.Item("网址…").Disabled(a.Busy.Peek()).OnClick(func() {
		a.openURLDialog(domain.TypeURL)
	})
	m.Item("Git 仓库…").Disabled(a.Busy.Peek()).OnClick(func() {
		a.openURLDialog(domain.TypeGitRepo)
	})
}

// openURLDialog starts the address dialog for one web type. Both share the
// same field and validation; only the type saved differs.
func (a *App) openURLDialog(kind domain.Type) {
	a.URLType = kind
	a.URLDraft.Set("")
	a.URLMessage.Set("")
	a.AddingURL.Set(true)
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

// dropLocal saves paths dropped from the system as local references. The
// paths are classified as file or folder without being opened or changed, and
// the notice says how many were added and names the first that failed.
func (a *App) dropLocal(paths []string) {
	library := a.Library
	if library == nil || len(paths) == 0 {
		return
	}
	a.start(Task{Label: "拖入收藏", Run: func(ctx context.Context) error {
		results, failures := library.SaveDropped(ctx, paths)
		a.Post(func() {
			if !a.Alive() {
				return
			}
			// The task's generic completion would only say "完成"; the drop
			// result names how many were saved and what failed.
			a.dropped = service.DropSummary(results, failures)
			if len(results) > 0 {
				a.selectResource(results[0].Resource.ID)
			}
		})
		return nil
	}})
}

// dataDialog is the data management panel: backup, restore, and the two export
// formats. Restoring replaces the library, so it asks in an alert before it
// starts; a backup or an export only writes a file the user chose.
func (a *App) dataDialog() {
	ui.Dialog(a.ManagingData, func(panel ui.Element) {
		panel.Label("数据管理")
		ui.Text("数据管理").Style(dialogTitleStyle)
		ui.Text("备份包含收藏、集合、标签与它们的归属，不含原始文件。").Style(dialogBodyStyle)
		ui.Show(func() bool { return a.DataMessage.Get() != "" }, func() {
			ui.Text(a.DataMessage).Style(s.FontSize(12))
		})
		ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Button("备份到文件…").Disabled(a.Busy).OnClick(func() {
				a.backupLibrary()
			})
			ui.Button("从备份恢复…").Disabled(a.Busy).OnClick(func() {
				a.askRestore()
			})
		})
		ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Button("导出 JSON…").Disabled(a.Busy).OnClick(func() {
				a.exportLibrary(service.ExportJSONSuffix)
			})
			ui.Button("导出 CSV…").Disabled(a.Busy).OnClick(func() {
				a.exportLibrary(service.ExportCSVSuffix)
			})
		})
		ui.Text("导入会合并到当前收藏库：同一引用复用已有记录，不会覆盖它的名称与备注。").Style(dialogBodyStyle)
		ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Button("导入 JSON…").Disabled(a.Busy).OnClick(func() {
				a.importLibrary(service.ImportJSON)
			})
			ui.Button("导入 CSV…").Disabled(a.Busy).OnClick(func() {
				a.importLibrary(service.ImportCSV)
			})
			ui.Button("导入书签 HTML…").Disabled(a.Busy).OnClick(func() {
				a.importLibrary(service.ImportHTML)
			})
		})
		ui.Text("JSON 保留集合、标签及归属；CSV 只含资源，缺少的集合与标签归属会在导入结果中说明；书签 HTML 会保留标题、地址与文件夹层次。").Style(dialogBodyStyle)
		ui.Row().Style(dialogRowStyle).Children(func() {
			ui.Button("关闭").OnClick(func() {
				a.ManagingData.Set(false)
			})
		})
	})
	a.restoreAlert()
}

// restoreAlert asks before the library is replaced. Escape and Cancel both
// leave the library untouched; the confirm button is worded with the effect
// rather than "OK", because it cannot be undone.
func (a *App) restoreAlert() {
	message := "当前收藏库将被备份内容替换，现有收藏、集合与标签不会保留。此操作不能撤销。"
	if a.RestoreBackup != "" {
		message += "\n\n备份文件：" + a.RestoreBackup
	}
	ui.AlertDialog(a.Restoring, "用备份替换当前收藏库？", message,
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "替换", Destructive: true, OnClick: func() {
			a.beginRestore()
		}},
	)
}

// askRestore picks the backup file, then opens the confirmation for it.
func (a *App) askRestore() {
	choose := a.ChooseBackup
	if choose == nil {
		a.DataMessage.Set("当前环境不能选择备份文件")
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
	a.Restoring.Set(true)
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
	a.Maintaining.Set("正在恢复收藏库")
	ok := a.start(Task{Label: "恢复收藏库", Run: func(ctx context.Context) error {
		taskErr = library.Restore(ctx, path)
		return taskErr
	}, After: func() {
		a.resetToEmptyQuery()
		a.DataMessage.Set("已从备份恢复收藏库")
		a.ManagingData.Set(true)
	}, Finally: func() {
		a.Maintaining.Set("")
		if taskErr != nil {
			// The failure notice belongs in the dialog, which is what the user
			// is looking at; the list's notice would be behind the modal.
			a.DataMessage.Set("恢复失败：" + taskErr.Error())
			a.ManagingData.Set(true)
		}
	}})
	if ok {
		a.Restoring.Set(false)
		a.RestoreBackup = ""
	}
}

// resetToEmptyQuery clears what described the library that was just replaced.
func (a *App) resetToEmptyQuery() {
	a.Query = domain.Query{}
	a.Keyword.Set("")
	a.appliedKeyword = ""
	a.shownKeyword = ""
	a.Chosen.Set("")
	a.Detail, a.DetailCollections, a.DetailTags = nil, nil, nil
	a.detailFor = ""
	a.syncFilters()
	a.EditTarget = ""
	a.Thumbs.reset()
	a.Icons = pageIcons{}
	a.Items = nil
	a.Next, a.More = nil, false
	a.open = nil
	a.bump()
}

// backupLibrary asks for a target and writes the backup in the background.
func (a *App) backupLibrary() {
	choose, library := a.ChooseSave, a.Library
	if choose == nil || library == nil {
		a.DataMessage.Set("当前环境不能保存备份")
		return
	}
	var target string
	var taskErr error
	a.Maintaining.Set("正在备份收藏库")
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
			a.DataMessage.Set("已备份到 " + target)
			a.ManagingData.Set(true)
		}
	}, Finally: func() {
		a.Maintaining.Set("")
		if taskErr != nil {
			a.DataMessage.Set("备份失败：" + taskErr.Error())
			a.ManagingData.Set(true)
		}
	}})
}

// exportLibrary writes one of the two export formats.
func (a *App) exportLibrary(suffix string) {
	choose, library := a.ChooseSave, a.Library
	if choose == nil || library == nil {
		a.DataMessage.Set("当前环境不能保存导出文件")
		return
	}
	var target string
	var taskErr error
	a.Maintaining.Set("正在导出收藏库")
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
			a.DataMessage.Set("已导出到 " + target)
			a.ManagingData.Set(true)
		}
	}, Finally: func() {
		a.Maintaining.Set("")
		if taskErr != nil {
			a.DataMessage.Set("导出失败：" + taskErr.Error())
			a.ManagingData.Set(true)
		}
	}})
}

// importLibrary asks for a file of the chosen format and merges it into the
// library in the background. The result stays in the data dialog, which is
// what the user is looking at: it says what was created, reused or could not
// be carried by the format.
func (a *App) importLibrary(kind string) {
	choose, library := a.ChooseImport, a.Library
	if choose == nil || library == nil {
		a.DataMessage.Set("当前环境不能选择导入文件")
		return
	}
	var target string
	var taskErr error
	var result service.ImportResult
	a.Maintaining.Set("正在导入收藏")
	a.start(Task{Label: "导入收藏", Run: func(ctx context.Context) error {
		path, err := choose(kind)
		if err != nil {
			taskErr = err
			return err
		}
		target = path
		if path == "" {
			return nil
		}
		result, taskErr = library.ImportFiles(ctx, kind, path)
		return taskErr
	}, After: func() {
		if target != "" {
			a.DataMessage.Set(result.Message())
			a.ManagingData.Set(true)
		}
	}, Finally: func() {
		a.Maintaining.Set("")
		if taskErr != nil {
			a.DataMessage.Set("导入失败：" + taskErr.Error())
			a.ManagingData.Set(true)
		}
	}})
}
