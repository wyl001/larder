package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

func openTestStore(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func TestPersistsAndEnforcesRelationships(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "library.db")
	s := openTestStore(t, path)
	err := s.Access(ctx, func(db *Session) error {
		_, err := db.Transaction([]sqlite.Statement{
			{SQL: "INSERT INTO resources (id,type,name,uri,source_platform,reference_key,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?)", Args: []any{"r", "FILE", "中文资料", "file:///tmp/a", "darwin", "darwin:/tmp/a", 1, 1}},
			{SQL: "INSERT INTO collections (id,name,created_at) VALUES ('parent','父集合',1)"},
			{SQL: "INSERT INTO collections (id,name,parent_id,created_at) VALUES ('child','子集合','parent',1)"},
			{SQL: "INSERT INTO tags (id,name) VALUES ('tag','资料')"},
			{SQL: "INSERT INTO resource_collections VALUES ('r','child')"},
			{SQL: "INSERT INTO resource_tags VALUES ('r','tag')"},
		})
		if err != nil {
			return err
		}
		for _, sql := range []string{
			"DELETE FROM collections WHERE id='parent'",
			"INSERT INTO resource_tags VALUES ('missing','tag')",
			"INSERT INTO resource_tags VALUES ('r','tag')",
			"INSERT INTO resources (id,type,name,uri,source_platform,reference_key,created_at,updated_at) SELECT 'duplicate',type,name,uri,source_platform,reference_key,created_at,updated_at FROM resources WHERE id='r'",
		} {
			if _, err := db.Execute(sql); err == nil {
				t.Errorf("约束没有拒绝操作：%s", sql)
			}
		}
		_, err = db.Execute("DELETE FROM tags WHERE id='tag'")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openTestStore(t, path)
	if err := s.Access(ctx, func(db *Session) error {
		rows, err := db.Query("SELECT name, status, (SELECT count(*) FROM resource_tags) FROM resources WHERE id='r'")
		if err != nil {
			return err
		}
		if len(rows.Values) != 1 || rows.Values[0][0] != "中文资料" || rows.Values[0][1] != "UNKNOWN" || rows.Values[0][2] != int64(0) {
			t.Fatalf("重启后的收藏或关联不正确：%v", rows.Values)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRejectsForeignAndFutureDatabaseWithoutMutation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		id    int
		ver   int
		want  error
		table string
	}{
		{"unmarked", 0, 0, ErrForeignDatabase, "original"},
		{"sqlite-prefix", 0, 0, ErrForeignDatabase, "sqliteXhistory"},
		{"foreign", 123, 0, ErrForeignDatabase, "original"},
		{"future", applicationID, schemaVersion + 1, ErrFutureVersion, "original"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "existing.db")
			db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Execute(ctx, "CREATE TABLE "+tc.table+" (value TEXT)"); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Execute(ctx, "INSERT INTO "+tc.table+" VALUES ('保留')"); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Execute(ctx, fmt.Sprintf("PRAGMA application_id = %d", tc.id)); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Execute(ctx, fmt.Sprintf("PRAGMA user_version = %d", tc.ver)); err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			if s, err := Open(ctx, path); !errors.Is(err, tc.want) {
				if s != nil {
					s.Close()
				}
				t.Fatalf("得到 %v，预期 %v", err, tc.want)
			}
			db, err = sqlite.Open(ctx, path, sqlite.OpenOptions{ReadOnly: true})
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			rows, err := db.Query(ctx, "SELECT value FROM "+tc.table)
			if err != nil || len(rows.Values) != 1 || rows.Values[0][0] != "保留" {
				t.Fatalf("原库被改变：%v, %v", rows.Values, err)
			}
			if id, err := integer(ctx, db, "PRAGMA application_id"); err != nil || id != int64(tc.id) {
				t.Fatalf("应用标识被改变：%v, %v", id, err)
			}
			if ver, err := integer(ctx, db, "PRAGMA user_version"); err != nil || ver != int64(tc.ver) {
				t.Fatalf("版本被改变：%v, %v", ver, err)
			}
		})
	}
}

func TestMigrationFailureRollsBackSchemaAndVersion(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:", sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := applyMigration(ctx, db, 1, "CREATE TABLE partial (id TEXT); INSERT INTO absent VALUES (1)"); err == nil {
		t.Fatal("损坏迁移没有失败")
	}
	for _, sql := range []string{
		"SELECT count(*) FROM sqlite_schema WHERE name='partial'",
		"PRAGMA application_id",
		"PRAGMA user_version",
	} {
		if got, err := integer(ctx, db, sql); err != nil || got != 0 {
			t.Fatalf("迁移残留：%s = %d, %v", sql, got, err)
		}
	}
	if err := migrate(ctx, db); err != nil {
		t.Fatalf("失败后不能重新迁移：%v", err)
	}
}

func TestMaintenanceExcludesAccessAndCloseCancelsWork(t *testing.T) {
	s := openTestStore(t, filepath.Join(t.TempDir(), "library.db"))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	accessStarted, releaseAccess := make(chan struct{}), make(chan struct{})
	accessDone := make(chan error, 1)
	go func() {
		accessDone <- s.Access(ctx, func(db *Session) error {
			close(accessStarted)
			select {
			case <-releaseAccess:
			case <-ctx.Done():
				return ctx.Err()
			}
			_, err := db.Execute("INSERT INTO tags VALUES ('saved','已完成')")
			return err
		})
	}()
	<-accessStarted
	maintenanceStarted, maintenanceDone := make(chan struct{}), make(chan error, 1)
	go func() {
		maintenanceDone <- s.Maintain(ctx, func(db *Session) error {
			rows, err := db.Query("SELECT name FROM tags WHERE id='saved'")
			if err != nil {
				return err
			}
			if len(rows.Values) != 1 {
				return errors.New("维护没有等待已有写入")
			}
			close(maintenanceStarted)
			<-db.Context().Done()
			return db.Context().Err()
		})
	}()
	close(releaseAccess)
	if err := <-accessDone; err != nil {
		t.Fatal(err)
	}
	select {
	case <-maintenanceStarted:
	case <-ctx.Done():
		t.Fatal("维护未开始")
	}
	waitCtx, cancelWait := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancelWait()
	if err := s.Access(waitCtx, func(*Session) error {
		t.Error("维护期间执行了普通访问")
		return nil
	}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-maintenanceDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("维护未被关闭取消：%v", err)
	}
	if err := s.Access(context.Background(), func(*Session) error { return nil }); !errors.Is(err, ErrClosed) {
		t.Fatalf("关闭后仍可访问：%v", err)
	}
}

func TestSessionCannotBeUsedAfterCallback(t *testing.T) {
	s := openTestStore(t, filepath.Join(t.TempDir(), "library.db"))
	var retained *Session
	if err := s.Access(context.Background(), func(db *Session) error { retained = db; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := retained.Execute("INSERT INTO tags VALUES ('late','过期')"); !errors.Is(err, ErrSessionEnded) {
		t.Fatalf("过期访问没有被拒绝：%v", err)
	}
}
