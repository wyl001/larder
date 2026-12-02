package store

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/egoist/mygo/plugins/sqlite"
)

func TestSecondInstanceCannotOpenSameLibrary(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "library.db")
	first := openTestStore(t, path)
	if _, err := Open(ctx, path); !errors.Is(err, ErrLocked) {
		t.Fatalf("同一收藏库被第二个实例打开：%v", err)
	}
	// The refused open must not disturb the owner's connection.
	if err := first.Access(ctx, func(db *Session) error {
		_, err := db.Execute("INSERT INTO tags VALUES ('held','占用中')")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second := openTestStore(t, path)
	if err := second.Access(ctx, func(db *Session) error {
		rows, err := db.Query("SELECT name FROM tags WHERE id='held'")
		if err != nil {
			return err
		}
		if len(rows.Values) != 1 || rows.Values[0][0] != "占用中" {
			t.Fatalf("重新打开后数据不正确：%v", rows.Values)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestFailedOpenReleasesLibraryLock(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "existing.db")
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Execute(ctx, "CREATE TABLE original (value TEXT)"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for attempt := 1; attempt <= 2; attempt++ {
		// A failed open has to release the library lock, so the next attempt
		// reports the foreign database again instead of ErrLocked.
		s, err := Open(ctx, path)
		if !errors.Is(err, ErrForeignDatabase) {
			if s != nil {
				s.Close()
			}
			t.Fatalf("第 %d 次打开：得到 %v，预期 %v", attempt, err, ErrForeignDatabase)
		}
	}
}

func TestConcurrentOpenElectsOneOwner(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "library.db")
	const attempts = 8
	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		owners []*Store
		locked int
	)
	for range attempts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := Open(ctx, path)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				owners = append(owners, s)
			case errors.Is(err, ErrLocked):
				locked++
			default:
				t.Errorf("意外错误：%v", err)
			}
		}()
	}
	wg.Wait()
	if len(owners) != 1 {
		t.Fatalf("%d 个实例同时打开了收藏库", len(owners))
	}
	if locked != attempts-1 {
		t.Fatalf("拒绝数量 %d，预期 %d", locked, attempts-1)
	}
	if err := owners[0].Close(); err != nil {
		t.Fatal(err)
	}
}
