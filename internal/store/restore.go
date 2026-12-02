package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// restoreMarkerName is the file written beside the library while a restore is
// swapping files. Its presence at startup means a restore did not finish, and
// the app must settle that before it opens the library; otherwise the next
// launch could create an empty library over data that is waiting to be put
// back.
const restoreMarkerName = "restore.json"

// RestoreMarker is what a restore records before it starts touching files, so
// a later launch can tell what it was doing and where the kept copy is.
type RestoreMarker struct {
	// Library is the active database file that was replaced.
	Library string `json:"library"`
	// Staged is the restored copy that was being swapped in.
	Staged string `json:"staged"`
	// Kept is the copy of the library as it was before the restore.
	Kept string `json:"kept"`
	// StartedAt is when the swap began, in UTC.
	StartedAt time.Time `json:"startedAt"`
}

func markerPath(library string) string {
	return filepath.Join(filepath.Dir(library), restoreMarkerName)
}

// WriteRestoreMarker records that a restore is about to replace library.
func WriteRestoreMarker(library string, marker RestoreMarker) error {
	data, err := json.Marshal(marker)
	if err != nil {
		return err
	}
	path := markerPath(library)
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, data, 0o600); err != nil {
		return fmt.Errorf("写入恢复标记：%w", err)
	}
	if err := os.Rename(temporary, path); err != nil {
		os.Remove(temporary)
		return fmt.Errorf("写入恢复标记：%w", err)
	}
	return nil
}

// ClearRestoreMarker removes the marker once the swap is settled.
func ClearRestoreMarker(library string) error {
	if err := os.Remove(markerPath(library)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("清除恢复标记：%w", err)
	}
	return nil
}

// PendingRestore reports whether a previous restore was interrupted, so the
// app can settle it before opening the library.
func PendingRestore(library string) bool {
	_, err := os.Stat(markerPath(library))
	return err == nil
}

// RecoverInterruptedRestore settles a restore that a previous launch did not
// finish, and reports what it did in a sentence for the user.
//
// The rules follow the approved design: the library as it was before the
// restore is preferred whenever it exists, because a failed restore must not
// cost the user the data they already had. The staged copy is only removed;
// it is either the backup that was being restored, which the user still
// holds, or a copy that could not be checked.
func RecoverInterruptedRestore(library string) (string, error) {
	data, err := os.ReadFile(markerPath(library))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("读取恢复标记：%w", err)
	}
	var marker RestoreMarker
	if err := json.Unmarshal(data, &marker); err != nil {
		// The marker itself is unreadable. Keep the files it may point at and
		// only drop the marker, so nothing is deleted on a guess.
		if clearErr := ClearRestoreMarker(library); clearErr != nil {
			return "", errors.Join(fmt.Errorf("恢复标记无法解析：%w", err), clearErr)
		}
		return "上次恢复未完成，恢复标记无法解析，已保留现有文件", nil
	}
	var message string
	switch {
	case fileExists(marker.Kept):
		// Put the pre-restore copy back. A library that has already been
		// replaced by the restored one is moved aside first, so nothing is
		// overwritten silently.
		if err := os.Rename(library, marker.Staged+".abandoned"); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("处理未完成的恢复：%w", err)
		}
		if err := os.Rename(marker.Kept, library); err != nil {
			return "", fmt.Errorf("恢复原收藏库：%w", err)
		}
		message = "上次恢复未完成，已恢复为恢复前的收藏库"
	case !fileExists(library):
		message = "上次恢复未完成，且找不到原收藏库副本，请检查数据目录"
	default:
		message = "上次恢复未完成，已保留当前收藏库"
	}
	os.Remove(marker.Staged)
	if err := ClearRestoreMarker(library); err != nil {
		return message, err
	}
	return message, nil
}

func fileExists(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}
