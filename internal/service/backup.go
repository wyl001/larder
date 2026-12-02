package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/wyl001/larder/internal/store"
)

// BackupSuffix is the file name a backup is offered with by default. The file
// itself is a complete SQLite library, not an archive of one.
const BackupSuffix = ".larderbackup"

// ErrBackupTarget reports a backup target the app must not write to.
var ErrBackupTarget = errors.New("不能把备份写到这里")

// Backup writes a complete copy of the library to target.
//
// The copy runs with the database connection closed and the library lock
// held, so it describes one moment and cannot straddle a write: SQLite's own
// backup statements are refused by this plugin, and copying the file under a
// live connection would be able to catch a half-written page.
//
// The bytes go to a temporary file beside the target first, which is renamed
// over it once written and flushed. A failing backup therefore leaves an
// existing backup as it was and does not leave a half file in its place.
func (l *Library) Backup(ctx context.Context, target string) error {
	if strings.TrimSpace(target) == "" {
		return fmt.Errorf("%w：没有选择保存位置", ErrBackupTarget)
	}
	target, err := filepath.Abs(target)
	if err != nil {
		return fmt.Errorf("%w：%v", ErrBackupTarget, err)
	}
	// The library file itself, or a file next to it that SQLite manages, must
	// never be a backup target: either would overwrite the live library.
	if err := refuseLibraryTarget(target, l.database.Path()); err != nil {
		return err
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("创建备份目录：%w", err)
	}
	temporary, err := os.CreateTemp(dir, "."+filepath.Base(target)+".tmp-*")
	if err != nil {
		return fmt.Errorf("创建备份临时文件：%w", err)
	}
	temporaryPath := temporary.Name()
	defer func() {
		temporary.Close()
		os.Remove(temporaryPath)
	}()

	written, err := l.copyLibrary(ctx, temporary)
	if err != nil {
		return err
	}
	if err := temporary.Sync(); err != nil {
		return fmt.Errorf("写入备份：%w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("写入备份：%w", err)
	}
	// The copy is a library only if it opens as one; checking it here means a
	// backup the user is told about can actually be restored.
	if err := store.ValidateLibraryFile(ctx, temporaryPath); err != nil {
		return fmt.Errorf("备份校验失败：%w", err)
	}
	if written == 0 {
		return fmt.Errorf("备份为空：%w", ErrBackupTarget)
	}
	if err := replaceFile(temporaryPath, target); err != nil {
		return err
	}
	return nil
}

// copyBytes copies src into dst and reports how many bytes it wrote.
func copyBytes(dst io.Writer, src io.Reader) (int64, error) {
	written, err := io.Copy(dst, src)
	if err != nil {
		return written, fmt.Errorf("复制收藏库：%w", err)
	}
	return written, nil
}

// copyLibrary copies the library file into dst while the connection is closed.
func (l *Library) copyLibrary(ctx context.Context, dst *os.File) (int64, error) {
	var written int64
	err := l.database.WithClosedConnection(ctx, func() error {
		source, err := os.Open(l.database.Path())
		if err != nil {
			return fmt.Errorf("读取收藏库：%w", err)
		}
		defer source.Close()
		written, err = copyBytes(dst, source)
		return err
	}, nil)
	return written, err
}

// refuseLibraryTarget refuses a target that is the live library or one of the
// files SQLite keeps beside it.
func refuseLibraryTarget(target, library string) error {
	if library == "" {
		return nil
	}
	same, err := samePath(target, library)
	if err != nil {
		return fmt.Errorf("%w：%v", ErrBackupTarget, err)
	}
	if same {
		return fmt.Errorf("%w：不能覆盖当前收藏库", ErrBackupTarget)
	}
	for _, suffix := range []string{"-journal", "-wal", "-shm", ".lock"} {
		if target == library+suffix {
			return fmt.Errorf("%w：这是收藏库的%s文件", ErrBackupTarget, suffix)
		}
	}
	return nil
}

// samePath reports whether two paths name the same file, resolving symbolic
// links so a backup cannot be aimed at the library through one.
func samePath(a, b string) (bool, error) {
	left, err := filepath.EvalSymlinks(a)
	if errors.Is(err, os.ErrNotExist) {
		// The target usually does not exist yet: its directory still has to
		// be resolved, because that is where the link would be.
		dir, dirErr := filepath.EvalSymlinks(filepath.Dir(a))
		if dirErr != nil {
			left, err = filepath.Abs(a)
		} else {
			left = filepath.Join(dir, filepath.Base(a))
		}
	} else if err != nil {
		return false, err
	}
	right, err := filepath.EvalSymlinks(b)
	if err != nil {
		return false, err
	}
	return left == right, nil
}

// DefaultBackupName is the file name offered in the save dialog: one per
// moment, so two backups of the same day do not overwrite each other.
func DefaultBackupName(now time.Time) string {
	return "Larder-" + now.Local().Format("20060102-150405") + BackupSuffix
}

// replaceFile moves a completed temporary file over target. It keeps the old
// target if the move fails, which a backup must do: a failed write may not
// leave the user with neither the old backup nor a new one.
func replaceFile(temporary, target string) error {
	err := os.Rename(temporary, target)
	if err == nil {
		return nil
	}
	if runtime.GOOS == "windows" {
		// Windows refuses to rename over an existing file. Removing it first
		// is the only way to replace it, and it happens after the new file is
		// complete, so the window without a backup is as short as possible.
		if removeErr := os.Remove(target); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			return fmt.Errorf("替换已有备份：%w", removeErr)
		}
		if retry := os.Rename(temporary, target); retry != nil {
			return fmt.Errorf("替换已有备份：%w", retry)
		}
		return nil
	}
	return fmt.Errorf("保存备份：%w", err)
}
