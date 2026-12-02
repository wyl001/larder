//go:build !windows

package store

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// acquireLibraryLock takes a non-blocking exclusive lock on path. A lock held
// by any other open file description, including one in this process, keeps
// this process from owning the same library.
func acquireLibraryLock(path string) (*fileLock, error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("创建收藏库锁文件：%w", err)
	}
	// Flock is advisory and per open file description, so a second handle on
	// the same path conflicts even when it belongs to this process.
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			return nil, ErrLocked
		}
		return nil, fmt.Errorf("锁定收藏库：%w", err)
	}
	return &fileLock{file: file}, nil
}

func (l *fileLock) release() error {
	unlockErr := unix.Flock(int(l.file.Fd()), unix.LOCK_UN)
	return errors.Join(unlockErr, l.file.Close())
}
