// Package platform keeps native desktop operations behind one boundary.
package platform

import (
	"fmt"
	"os"

	"github.com/egoist/mygo"
)

// ChooseFile and ChooseFolder block their caller; invoke them in a worker.
// An empty path with no error means that the user canceled.
func ChooseFile(parent *mygo.Window) (string, error) {
	return choose(parent, false)
}

func ChooseFolder(parent *mygo.Window) (string, error) {
	return choose(parent, true)
}

func choose(parent *mygo.Window, directory bool) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: parent, Directory: directory})
	if err != nil {
		return "", fmt.Errorf("选择本地资源：%w", err)
	}
	if len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

func ChooseSavePath(parent *mygo.Window, name string) (string, error) {
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: parent, DefaultPath: name})
	if err != nil {
		return "", fmt.Errorf("选择保存位置：%w", err)
	}
	return path, nil
}

func OpenPath(path string) error { return mygo.Shell.OpenPath(path) }

func OpenURL(url string) error { return mygo.Shell.OpenExternal(url) }

// Reveal checks the path before requesting selection in the file manager.
// MyGo v0.10.0 does not report whether the system accepted this request.
func Reveal(path string) error {
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("无法定位本地资源：%w", err)
	}
	mygo.Shell.ShowItemInFolder(path)
	return nil
}
