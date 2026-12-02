package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/wyl001/larder/internal/store"
)

// ErrRestoreSource reports a backup that cannot be restored.
var ErrRestoreSource = errors.New("不能从这个文件恢复")

// Restore replaces the library with the contents of backup.
//
// The whole library is replaced, never merged: the design and the user's
// confirmation both say a restore is "come back to exactly this library". The
// steps are ordered so that the worst outcome of a failure is the library the
// user already had:
//
//  1. The backup is copied to a staged file in the library's directory. The
//     user's file is not touched from here on.
//  2. The staged copy is checked read-only: application identifier, integrity,
//     associations and version. A backup this program cannot read stops here,
//     before the active library is touched.
//  3. A marker records the swap that is about to happen, so a launch after a
//     crash mid-swap can put the old library back instead of creating an empty
//     one.
//  4. The active file is renamed aside, the staged one is renamed into place,
//     and the library is opened again. Only an open that succeeds completes
//     the restore.
//  5. Any failure after the swap renames the kept copy back before the error
//     is reported.
func (l *Library) Restore(ctx context.Context, backup string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	source, err := filepath.Abs(backup)
	if err != nil {
		return fmt.Errorf("%w：%v", ErrRestoreSource, err)
	}
	library := l.database.Path()
	same, err := samePath(source, library)
	if err != nil {
		return fmt.Errorf("%w：%v", ErrRestoreSource, err)
	}
	if same {
		return store.ErrRestoreSameLibrary
	}
	dir := filepath.Dir(library)
	staged, err := stageCopy(source, dir)
	if err != nil {
		return err
	}
	// From here the staged file is the app's own; every path below removes it
	// unless it becomes the library.
	keep := false
	defer func() {
		if !keep {
			os.Remove(staged)
		}
	}()
	if err := store.ValidateLibraryFile(ctx, staged); err != nil {
		return fmt.Errorf("%w：%v", ErrRestoreSource, err)
	}
	kept := filepath.Join(dir, fmt.Sprintf("%s.pre-restore-%d", filepath.Base(library), time.Now().UnixNano()))
	if err := store.WriteRestoreMarker(library, store.RestoreMarker{Library: library, Staged: staged, Kept: kept, StartedAt: time.Now().UTC()}); err != nil {
		return err
	}
	swapped := false
	renamed := false
	err = l.database.WithClosedConnection(ctx, func() error {
		// The staged copy was just validated; it is moved into place in two
		// renames so a failure leaves the old file under its own name.
		if err := os.Rename(library, kept); err != nil {
			return fmt.Errorf("保留原收藏库：%w", err)
		}
		renamed = true
		if err := os.Rename(staged, library); err != nil {
			if restoreErr := os.Rename(kept, library); restoreErr != nil {
				return errors.Join(fmt.Errorf("放置恢复的收藏库：%w", err), fmt.Errorf("回退原收藏库：%w", restoreErr))
			}
			return fmt.Errorf("放置恢复的收藏库：%w", err)
		}
		swapped = true
		keep = true
		return nil
	}, func() error {
		// The swapped-in library could not be opened: put the kept copy back
		// under the active name, so the app keeps the data it had.
		if err := os.Rename(library, staged); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("移开无法打开的收藏库：%w", err)
		}
		if err := os.Rename(kept, library); err != nil {
			return fmt.Errorf("回退原收藏库：%w", err)
		}
		swapped = false
		return nil
	})
	if err != nil {
		// The marker describes a swap in progress. When no rename happened, or
		// when the undo put the old library back, the marker's story is no
		// longer true: leaving it would make the next launch "recover" from a
		// restore that never got anywhere, possibly over a newer library.
		// Keep the staged copy and the marker only when the library might be
		// mid-swap: a quit during the window, or a window that could not open
		// the library again and could not undo. Everything else leaves the old
		// library in place, so the marker and the copy go.
		halfSwapped := renamed && (errors.Is(err, store.ErrUnavailable) || errors.Is(err, store.ErrClosed))
		if halfSwapped {
			keep = true
		} else {
			store.ClearRestoreMarker(library)
			os.Remove(staged)
		}
		return err
	}
	if !swapped {
		return fmt.Errorf("恢复没有完成：%w", ErrRestoreSource)
	}
	// The restore is complete: the marker is what makes a later launch redo
	// the swap, so it goes now that the library opens.
	if err := store.ClearRestoreMarker(library); err != nil {
		return err
	}
	// Keep one copy of the replaced library for the user; older ones from
	// earlier restores are not kept forever.
	pruneKeptCopies(dir, filepath.Base(library), kept)
	return nil
}

// stageCopy writes the backup to a private file in the library's directory.
// Copying first means the restore never reads the user's file twice and cannot
// be broken by the user moving or editing it during the swap.
func stageCopy(source, dir string) (string, error) {
	input, err := os.Open(source)
	if err != nil {
		return "", fmt.Errorf("%w：无法读取备份文件：%v", ErrRestoreSource, err)
	}
	defer input.Close()
	staged, err := os.CreateTemp(dir, "restore-*.db")
	if err != nil {
		return "", fmt.Errorf("准备恢复暂存文件：%w", err)
	}
	stagedPath := staged.Name()
	_, copyErr := copyBytes(staged, input)
	syncErr := staged.Sync()
	closeErr := staged.Close()
	if err := errors.Join(copyErr, syncErr, closeErr); err != nil {
		os.Remove(stagedPath)
		return "", err
	}
	return stagedPath, nil
}

// pruneKeptCopies removes the copies earlier restores kept, now that this
// restore has a copy of its own. The newest one is kept: it is what the user
// would put back if they restored the wrong file.
func pruneKeptCopies(dir, base, keep string) {
	matches, err := filepath.Glob(filepath.Join(dir, globEscape(base)+".pre-restore-*"))
	if err != nil {
		return
	}
	for _, match := range matches {
		if match == keep {
			continue
		}
		os.Remove(match)
	}
}

// globEscape makes a file name safe to use as a literal filepath.Glob pattern.
func globEscape(name string) string {
	out := make([]rune, 0, len(name))
	for _, r := range name {
		switch r {
		case '*', '?', '[', '\\':
			out = append(out, '\\', r)
		default:
			out = append(out, r)
		}
	}
	return string(out)
}
