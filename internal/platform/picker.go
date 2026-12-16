package platform

import (
	"fmt"

	"github.com/wyl001/larder/internal/domain"

	"github.com/egoist/mygo"
)

// LocalFilters are the file filters the pickers use for each local type. A
// type with no filter accepts every file: the user chose "file", so narrowing
// the dialog to guessed extensions would hide files they may want.
func LocalFilters(kind domain.Type) []mygo.FileFilter {
	switch kind {
	case domain.TypeImage:
		return []mygo.FileFilter{{Name: "图片", MIMETypes: []string{"image/*"}}}
	case domain.TypeVideo:
		return []mygo.FileFilter{{Name: "视频", MIMETypes: []string{"video/*"}}}
	}
	return nil
}

// ChooseLocal opens the system picker for one local resource type. Folders are
// picked as directories; a file type keeps its own filter. An empty path with
// no error means the user canceled.
func ChooseLocal(parent *mygo.Window, kind domain.Type) (string, error) {
	if !kind.Local() {
		return "", fmt.Errorf("「%s」不是本地资源类型", kind)
	}
	directory := kind == domain.TypeFolder
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:    parent,
		Directory: directory,
		Filters:   LocalFilters(kind),
	})
	if err != nil {
		return "", fmt.Errorf("选择%s：%w", kind, err)
	}
	if len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

// ChooseBackup opens the picker for a backup file. The extension filter is a
// convenience: the file is validated before it is used, so a backup renamed by
// hand can still be chosen through the "all files" filter.
func ChooseBackup(parent *mygo.Window) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: parent,
		Filters: []mygo.FileFilter{
			{Name: "Larder 备份", Extensions: []string{"larderbackup", "db", "sqlite"}},
			{Name: "所有文件", Extensions: []string{"*"}},
		},
	})
	if err != nil {
		return "", fmt.Errorf("选择备份文件：%w", err)
	}
	if len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

// ChooseImport opens the picker for one import format. The filter narrows the
// dialog to the format the user chose; the content is validated after reading,
// so a file with the wrong contents is refused rather than guessed at.
func ChooseImport(parent *mygo.Window, kind string) (string, error) {
	var filters []mygo.FileFilter
	name := "导入文件"
	switch kind {
	case "json":
		name = "Larder JSON 导出"
		filters = []mygo.FileFilter{{Name: name, Extensions: []string{"json"}}}
	case "csv":
		name = "Larder CSV 导出"
		filters = []mygo.FileFilter{{Name: name, Extensions: []string{"csv"}}}
	case "html":
		name = "浏览器书签"
		filters = []mygo.FileFilter{{Name: name, Extensions: []string{"html", "htm"}}}
	}
	filters = append(filters, mygo.FileFilter{Name: "所有文件", Extensions: []string{"*"}})
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Filters: filters})
	if err != nil {
		return "", fmt.Errorf("选择%s：%w", name, err)
	}
	if len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}
