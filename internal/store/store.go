// Package store owns the application's single SQLite connection.
package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/plugins/sqlite"
)

var (
	ErrClosed       = errors.New("收藏库已关闭")
	ErrSessionEnded = errors.New("数据库访问已结束")
)

// Store serializes whole operations, including read/check/write sequences.
// UI code must call it from a worker, never from a view or main-thread action.
type Store struct {
	db   *sqlite.DB
	lock *fileLock
	path string
	// brokenErr is set when the connection could not be opened again after a
	// maintenance window; every later operation reports it instead of
	// pretending the library is usable.
	brokenErr error
	gate      chan struct{}
	life      context.Context
	cancel    context.CancelFunc
	close     sync.Once
	closeErr  error
}

func Open(ctx context.Context, path string) (*Store, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if path == "" {
		return nil, errors.New("收藏库路径不能为空")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("创建收藏库目录：%w", err)
	}
	// Take the library lock before SQLite touches the file, so a second
	// instance fails with ErrLocked instead of opening a writable connection.
	lock, err := acquireLibraryLock(path + ".lock")
	if err != nil {
		return nil, err
	}
	db, err := openDatabase(ctx, path)
	if err != nil {
		return nil, errors.Join(err, lock.release())
	}
	life, cancel := context.WithCancel(context.Background())
	s := &Store{db: db, lock: lock, path: path, gate: make(chan struct{}, 1), life: life, cancel: cancel}
	s.gate <- struct{}{}
	return s, nil
}

// openDatabase opens the file and brings it to the version this program
// needs. It is the one place that opens the library, so the startup path and
// a maintenance window agree on what a usable library is.
func openDatabase(ctx context.Context, path string) (*sqlite.DB, error) {
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
	if err != nil {
		return nil, fmt.Errorf("打开收藏库：%w", err)
	}
	if err := migrate(ctx, db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return db, nil
}

// Session is valid only inside Access or Maintain. Do not retain it, start
// goroutines with it, or re-enter the Store from its callback.
type Session struct {
	db     *sqlite.DB
	ctx    context.Context
	active atomic.Bool
}

func (s *Session) Context() context.Context { return s.ctx }

func (s *Session) Execute(sql string, args ...any) (sqlite.Result, error) {
	if !s.active.Load() {
		return sqlite.Result{}, ErrSessionEnded
	}
	return s.db.Execute(s.ctx, sql, args...)
}

func (s *Session) Query(sql string, args ...any) (sqlite.Rows, error) {
	if !s.active.Load() {
		return sqlite.Rows{}, ErrSessionEnded
	}
	return s.db.Query(s.ctx, sql, args...)
}

func (s *Session) Transaction(statements []sqlite.Statement) ([]sqlite.Result, error) {
	if !s.active.Load() {
		return nil, ErrSessionEnded
	}
	return s.db.Transaction(s.ctx, statements)
}

func (s *Store) Access(ctx context.Context, fn func(*Session) error) error {
	return s.exclusive(ctx, fn)
}

// Maintain waits for the current operation and freezes all other access for
// the entire callback, including multi-page exports. It must not call Access.
func (s *Store) Maintain(ctx context.Context, fn func(*Session) error) error {
	return s.exclusive(ctx, fn)
}

func (s *Store) exclusive(ctx context.Context, fn func(*Session) error) error {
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
	work, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.life, cancel)
	defer cancel()
	defer stop()
	session := &Session{db: s.db, ctx: work}
	session.active.Store(true)
	defer session.active.Store(false)
	return fn(session)
}

// Close rejects new operations, cancels ongoing work and waits for its owner
// before closing SQLite. It is safe to call more than once.
func (s *Store) Close() error {
	s.close.Do(func() {
		s.cancel()
		<-s.gate
		defer func() { s.gate <- struct{}{} }()
		// Release the library lock last: a new instance must not open the
		// library while this one is still closing its connection.
		err := s.closeConnection()
		if s.lock != nil {
			err = errors.Join(err, s.lock.release())
		}
		s.closeErr = err
	})
	return s.closeErr
}
