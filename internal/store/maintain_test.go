package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// seedTag writes one row through the public API, so a test can tell an empty
// library from a restored one.
func seedTag(t *testing.T, s *Store, id, name string) {
	t.Helper()
	if err := s.Access(context.Background(), func(db *Session) error {
		_, err := db.Execute("INSERT INTO tags VALUES (?,?)", id, name)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func tagNames(t *testing.T, s *Store) []string {
	t.Helper()
	var names []string
	if err := s.Access(context.Background(), func(db *Session) error {
		rows, err := db.Query("SELECT name FROM tags ORDER BY name")
		if err != nil {
			return err
		}
		for _, values := range rows.Values {
			if name, ok := values[0].(string); ok {
				names = append(names, name)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return names
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	data, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestWithClosedConnectionCopiesConsistentLibrary proves the window a backup
// runs in: the connection is closed while the callback runs, the file it
// copies is a complete library, and ordinary access resumes afterwards.
func TestWithClosedConnectionCopiesConsistentLibrary(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "library.db")
	s := openTestStore(t, path)
	seedTag(t, s, "t1", "写作")

	backup := filepath.Join(t.TempDir(), "backup.db")
	called := false
	if err := s.WithClosedConnection(ctx, func() error {
		called = true
		// The callback runs with no connection: an ordinary access must wait,
		// so it cannot copy a half-written file from this side either.
		if _, statErr := os.Stat(path); statErr != nil {
			return statErr
		}
		copyFile(t, path, backup)
		return nil
	}, nil); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("没有运行回调")
	}
	// The library keeps working, and the copy is a library of its own.
	seedTag(t, s, "t2", "阅读")
	if got, want := strings.Join(tagNames(t, s), ","), "写作,阅读"; got != want {
		t.Fatalf("重启后的标签为 %q，预期 %q", got, want)
	}
	copied := openTestStore(t, backup)
	if got, want := strings.Join(tagNames(t, copied), ","), "写作"; got != want {
		t.Fatalf("备份中的标签为 %q，预期 %q", got, want)
	}
}

// TestWithClosedConnectionKeepsTheLibraryLock checks the property the backup
// design depends on: during the window the file cannot be opened by a second
// instance, so nothing writes to the file being copied.
func TestWithClosedConnectionKeepsTheLibraryLock(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "library.db")
	s := openTestStore(t, path)
	seedTag(t, s, "t1", "写作")

	blocked := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- s.WithClosedConnection(ctx, func() error {
			close(blocked)
			<-release
			return nil
		}, nil)
	}()
	<-blocked
	if _, err := Open(ctx, path); !errors.Is(err, ErrLocked) {
		t.Errorf("维护窗口内第二个实例得到 %v，预期 ErrLocked", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// The lock is still this instance's after the window.
	if _, err := Open(ctx, path); !errors.Is(err, ErrLocked) {
		t.Errorf("窗口结束后第二个实例得到 %v，预期 ErrLocked", err)
	}
}

// TestWithClosedConnectionWaitsForAccess shows the window waits for a write in
// progress instead of copying the file under it.
func TestWithClosedConnectionWaitsForAccess(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s := openTestStore(t, filepath.Join(t.TempDir(), "library.db"))
	started, release := make(chan struct{}), make(chan struct{})
	accessDone := make(chan error, 1)
	go func() {
		accessDone <- s.Access(ctx, func(db *Session) error {
			close(started)
			<-release
			_, err := db.Execute("INSERT INTO tags VALUES ('a','写入')")
			return err
		})
	}()
	<-started
	windowDone := make(chan error, 1)
	go func() {
		windowDone <- s.WithClosedConnection(ctx, func() error { return nil }, nil)
	}()
	close(release)
	if err := <-accessDone; err != nil {
		t.Fatal(err)
	}
	if err := <-windowDone; err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(tagNames(t, s), ","); got != "写入" {
		t.Fatalf("维护后读到 %q", got)
	}
}

// TestWithClosedConnectionFailureReopensLibrary checks that a callback failure
// leaves a usable library: the backup did not happen, but the app keeps
// running with its data.
func TestWithClosedConnectionFailureReopensLibrary(t *testing.T) {
	s := openTestStore(t, filepath.Join(t.TempDir(), "library.db"))
	seedTag(t, s, "t1", "写作")
	boom := errors.New("磁盘已满")
	err := s.WithClosedConnection(context.Background(), func() error { return boom }, nil)
	if !errors.Is(err, boom) {
		t.Fatalf("得到 %v，预期回调错误", err)
	}
	if got := strings.Join(tagNames(t, s), ","); got != "写作" {
		t.Fatalf("失败后标签为 %q", got)
	}
}

// TestWithClosedConnectionUndoRunsWhenReopeningFails is the failed-restore
// path: the file that was swapped in cannot be opened, the undo puts the old
// one back, and the library works again with the data it had.
func TestWithClosedConnectionUndoRunsWhenReopeningFails(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "library.db")
	s := openTestStore(t, path)
	seedTag(t, s, "t1", "写作")

	kept := filepath.Join(t.TempDir(), "kept.db")
	copyFile(t, path, kept)

	undone := false
	err := s.WithClosedConnection(ctx, func() error {
		// Swap in a file that is not this product's library.
		foreign := filepath.Join(t.TempDir(), "foreign.db")
		if err := os.WriteFile(foreign, []byte("not a sqlite library"), 0o600); err != nil {
			return err
		}
		data, err := os.ReadFile(foreign)
		if err != nil {
			return err
		}
		return os.WriteFile(path, data, 0o600)
	}, func() error {
		undone = true
		return copyFileErr(kept, path)
	})
	if err == nil {
		t.Fatal("不可打开的库被当成了成功")
	}
	if !undone {
		t.Fatal("没有回退")
	}
	if got := strings.Join(tagNames(t, s), ","); got != "写作" {
		t.Fatalf("回退后标签为 %q", got)
	}
}

func copyFileErr(from, to string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, data, 0o600)
}

// TestWithClosedConnectionRefusesAfterClose makes sure a maintenance window
// cannot run on a Store the app already closed.
func TestWithClosedConnectionRefusesAfterClose(t *testing.T) {
	s := openTestStore(t, filepath.Join(t.TempDir(), "library.db"))
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.WithClosedConnection(context.Background(), func() error {
		t.Error("关闭后仍运行了回调")
		return nil
	}, nil); !errors.Is(err, ErrClosed) {
		t.Fatalf("得到 %v，预期 ErrClosed", err)
	}
}

// TestInterruptedRestorePutsTheOldLibraryBack covers a launch that finds the
// marker of an unfinished restore: the pre-restore copy wins, and the staged
// copy is dropped.
func TestInterruptedRestorePutsTheOldLibraryBack(t *testing.T) {
	dir := t.TempDir()
	library := filepath.Join(dir, "larder.db")
	kept := filepath.Join(dir, "larder.db.pre-restore-1")
	staged := filepath.Join(dir, "restore-1.db")
	if err := os.WriteFile(library, []byte("restored"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kept, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("staged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteRestoreMarker(library, RestoreMarker{Library: library, Staged: staged, Kept: kept}); err != nil {
		t.Fatal(err)
	}
	if !PendingRestore(library) {
		t.Fatal("没有发现未完成的恢复")
	}
	message, err := RecoverInterruptedRestore(library)
	if err != nil {
		t.Fatal(err)
	}
	if message == "" {
		t.Fatal("没有说明处理结果")
	}
	if data, err := os.ReadFile(library); err != nil || string(data) != "original" {
		t.Fatalf("活动库为 %q（%v），预期恢复前的副本", string(data), err)
	}
	if PendingRestore(library) {
		t.Fatal("标记没有清除")
	}
	if fileExists(staged) {
		t.Fatal("暂存副本没有清理")
	}
}

// TestInterruptedRestoreWithoutMarkerDoesNothing keeps the startup path from
// touching a library that has no marker.
func TestInterruptedRestoreWithoutMarkerDoesNothing(t *testing.T) {
	library := filepath.Join(t.TempDir(), "larder.db")
	if err := os.WriteFile(library, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if PendingRestore(library) {
		t.Fatal("没有标记却报告了未完成的恢复")
	}
	message, err := RecoverInterruptedRestore(library)
	if err != nil || message != "" {
		t.Fatalf("得到 %q / %v，预期什么都不做", message, err)
	}
	if data, _ := os.ReadFile(library); string(data) != "mine" {
		t.Fatalf("库被改成了 %q", string(data))
	}
}

// TestCloseDuringMaintenanceEndsBoth protects the quit path: closing the app
// while a backup window is open must not deadlock, and the window must not
// open a library the closing Store has given up.
func TestCloseDuringMaintenanceEndsBoth(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t, filepath.Join(t.TempDir(), "library.db"))
	enter := make(chan struct{})
	release := make(chan struct{})
	windowDone := make(chan error, 1)
	go func() {
		windowDone <- s.WithClosedConnection(ctx, func() error {
			close(enter)
			<-release
			return nil
		}, nil)
	}()
	<-enter
	closed := make(chan error, 1)
	go func() { closed <- s.Close() }()
	// Closing cancels the Store's life; the window notices after its callback
	// and returns without opening the library again.
	s.cancel()
	close(release)
	if err := <-windowDone; err == nil {
		t.Fatal("关闭期间的维护窗口被当成了成功")
	}
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
	if err := s.Access(ctx, func(*Session) error { return nil }); !errors.Is(err, ErrClosed) {
		t.Fatalf("关闭后仍可访问：%v", err)
	}
}
