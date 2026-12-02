package store

import (
	"errors"
	"os"
)

// ErrLocked reports that another process holds the library lock. It is
// returned before SQLite is opened, so there is no connection to close.
var ErrLocked = errors.New("收藏库正在被另一个 Larder 实例使用")

// fileLock is the exclusive library lock held for the life of a Store.
//
// MyGo's instance lock covers a normal launch, but it returns success when it
// cannot create its own lock file (for example a read-only temporary
// directory), so it alone cannot keep two processes from writing the same
// library. This lock is taken on <library>.lock beside the database and is
// released by the OS when the process exits, including a crash. The lock file
// itself may stay on disk: only the OS lock decides ownership, so it is never
// removed, which would let two processes lock different inodes of the same
// path.
type fileLock struct {
	file *os.File
}
