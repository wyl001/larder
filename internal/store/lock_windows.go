//go:build windows

package store

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// acquireLibraryLock takes a non-blocking exclusive lock on path. A lock held
// by any other handle, including one in this process, keeps this process from
// owning the same library.
func acquireLibraryLock(path string) (*fileLock, error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("创建收藏库锁文件：%w", err)
	}
	// Lock the first byte; the file contents are irrelevant, the handle owns
	// the lock and closing it releases the lock even after a crash.
	err = windows.LockFileEx(windows.Handle(file.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0, 1, 0, new(windows.Overlapped))
	if err != nil {
		file.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, ErrLocked
		}
		return nil, fmt.Errorf("锁定收藏库：%w", err)
	}
	return &fileLock{file: file}, nil
}

func (l *fileLock) release() error {
	unlockErr := windows.UnlockFileEx(windows.Handle(l.file.Fd()), 0, 1, 0, new(windows.Overlapped))
	return errors.Join(unlockErr, l.file.Close())
}
