package store

import (
	"context"
	"errors"
	"fmt"
	"os"
)

// ErrUnavailable reports that the connection to the library could not be
// opened again after a maintenance window. The file itself is untouched: the
// app must stop using the Store and tell the user where the data is, rather
// than keep writing to a connection it no longer has.
var ErrUnavailable = errors.New("收藏库当前不可用，请重启应用或从备份恢复")

// ErrRolledBack reports that a maintenance window's undo ran and the library
// is open again with the data it had before. A caller that wrote a marker for
// the operation can tell this apart from "the library is stuck half swapped".
var ErrRolledBack = errors.New("维护操作已回退到原收藏库")

// Path is the database file this Store owns, as it was opened.
func (s *Store) Path() string { return s.path }

// WithClosedConnection runs fn with the database connection closed, then
// opens the library again.
//
// It exists for the operations that cannot run against a live connection:
// copying the whole database for a backup, and replacing the file by a
// restore. The library lock stays held for the entire window, so no second
// instance can open the file while it is being copied or swapped.
//
// fn must not use the Store or any Session: it runs with no connection. When
// fn succeeded but opening the library again fails, undo runs with the
// connection still closed, and the library is opened once more; undo is
// optional (nil for a read-only window such as a backup). When fn failed, the
// connection is still opened again, because the app keeps running either way.
//
// A failure to open the library twice, or an undo that failed, leaves the
// Store unusable: it returns ErrUnavailable joined with the reasons, and
// every later call reports it. Closing the Store during the window makes the
// call return ErrClosed without opening the library again.
func (s *Store) WithClosedConnection(ctx context.Context, fn, undo func() error) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.life.Done():
		return ErrClosed
	case <-s.gate:
	}
	defer func() { s.gate <- struct{}{} }()
	if err := s.ready(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.closeConnection(); err != nil {
		// The connection is in an unknown state; try to open it again so the
		// app is not left without a library because a backup could not start.
		if reopen := s.openConnection(ctx); reopen != nil {
			return s.broken(errors.Join(ErrUnavailable, err, reopen))
		}
		return err
	}
	fnErr := fn()
	if s.life.Err() != nil {
		// The app is quitting: do not open the library again, and let Close
		// release the lock it is waiting for.
		return errors.Join(fnErr, ErrClosed)
	}
	if fnErr == nil {
		err := s.openConnection(ctx)
		if err == nil {
			return nil
		}
		if undo == nil || s.life.Err() != nil {
			return s.broken(errors.Join(fmt.Errorf("重新打开收藏库：%w", err), ErrUnavailable))
		}
		// The library that was swapped in cannot be opened. Put the old one
		// back before reporting, so a failed restore does not leave the app
		// without its data.
		if undoErr := undo(); undoErr != nil {
			reopenErr := s.openConnection(ctx)
			return s.broken(errors.Join(
				ErrUnavailable,
				fmt.Errorf("恢复后无法打开收藏库：%w", err),
				fmt.Errorf("回退失败：%w", undoErr),
				reopenErr,
			))
		}
		if reopen := s.openConnection(ctx); reopen != nil {
			return s.broken(errors.Join(
				ErrUnavailable,
				fmt.Errorf("恢复后无法打开收藏库：%w", err),
				fmt.Errorf("回退后仍无法打开：%w", reopen),
			))
		}
		return fmt.Errorf("%w：%v", ErrRolledBack, err)
	}
	// fn failed: the file it was working on may be half written, but the
	// active library is still the one that was open, so open it again.
	if err := s.openConnection(ctx); err != nil {
		return s.broken(errors.Join(ErrUnavailable, fnErr, fmt.Errorf("重新打开收藏库：%w", err)))
	}
	return fnErr
}

// ready reports why the Store cannot run an operation now.
func (s *Store) ready() error {
	if s.brokenErr != nil {
		return s.brokenErr
	}
	if s.life.Err() != nil {
		return ErrClosed
	}
	return nil
}

// broken records that the Store has no usable connection and refuses every
// later operation with err.
func (s *Store) broken(err error) error {
	s.brokenErr = err
	return err
}

func (s *Store) closeConnection() error {
	if s.db == nil {
		return nil
	}
	db := s.db
	s.db = nil
	return db.Close()
}

func (s *Store) openConnection(ctx context.Context) error {
	if s.db != nil {
		return nil
	}
	// A missing file is not an empty library. Opening would create one, which
	// is right for the first launch but wrong inside a maintenance window: a
	// window that moved the file aside and then failed must not leave the app
	// quietly working on a new, empty library while the data sits beside it.
	if _, err := os.Stat(s.path); err != nil {
		return fmt.Errorf("打开收藏库：%w", err)
	}
	db, err := openDatabase(ctx, s.path)
	if err != nil {
		return err
	}
	s.db = db
	return nil
}
