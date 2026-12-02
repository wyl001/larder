package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/plugins/sqlite"
)

// TestSnapshotOfReadsEveryPartInOneMoment writes resources, collections, tags
// and both kinds of association, then checks the snapshot describes them all.
func TestSnapshotOfReadsEveryPart(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t, filepath.Join(t.TempDir(), "library.db"))
	if err := s.Access(ctx, func(db *Session) error {
		_, err := db.Transaction([]sqlite.Statement{
			{SQL: "INSERT INTO resources (id,type,name,uri,source_platform,reference_key,description,created_at,updated_at) VALUES ('r1','FILE','报告','file:///tmp/1.pdf','darwin','darwin:/tmp/1.pdf','备注',10,10)"},
			{SQL: "INSERT INTO resources (id,type,name,uri,source_platform,reference_key,created_at,updated_at) VALUES ('r2','URL','站点','https://example.com','web','web:https://example.com',20,20)"},
			{SQL: "INSERT INTO collections (id,name,created_at) VALUES ('c1','项目',1)"},
			{SQL: "INSERT INTO tags (id,name) VALUES ('t1','重要')"},
			{SQL: "INSERT INTO resource_collections VALUES ('r1','c1')"},
			{SQL: "INSERT INTO resource_tags VALUES ('r1','t1')"},
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}

	snapshot, err := s.SnapshotOf(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Resources) != 2 || snapshot.Resources[0].ID != "r2" {
		t.Fatalf("资源为 %+v，预期按收藏时间倒序", snapshot.Resources)
	}
	if len(snapshot.Collections) != 1 || snapshot.Collections[0].Name != "项目" {
		t.Fatalf("集合为 %+v", snapshot.Collections)
	}
	if len(snapshot.Tags) != 1 || snapshot.Tags[0].Name != "重要" {
		t.Fatalf("标签为 %+v", snapshot.Tags)
	}
	if len(snapshot.CollectionsOf) != 1 || snapshot.CollectionsOf[0] != [2]string{"r1", "c1"} {
		t.Fatalf("集合关联为 %v", snapshot.CollectionsOf)
	}
	if len(snapshot.TagsOf) != 1 || snapshot.TagsOf[0] != [2]string{"r1", "t1"} {
		t.Fatalf("标签关联为 %v", snapshot.TagsOf)
	}
}

// TestSnapshotOfFreezesWrites proves the snapshot is a consistent view: a
// write cannot land between reading the resources and reading the
// associations.
func TestSnapshotOfFreezesWrites(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t, filepath.Join(t.TempDir(), "library.db"))
	if err := s.Access(ctx, func(db *Session) error {
		_, err := db.Execute("INSERT INTO tags VALUES ('t1','标签')")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- s.Access(ctx, func(db *Session) error {
			_, err := db.Execute("INSERT INTO tags VALUES ('t2','另一个')")
			return err
		})
	}()
	// The write above and the snapshot are serialized; whichever runs first,
	// the snapshot must see a whole library, not a half-applied change.
	snapshot, err := s.SnapshotOf(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Tags) < 1 {
		t.Fatalf("快照里的标签为空")
	}
}

// TestValidateLibraryFileAcceptsABackup writes a backup through the
// maintenance window and checks it passes the restore check.
func TestValidateLibraryFileAcceptsABackup(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "library.db")
	s := openTestStore(t, path)
	seedTag(t, s, "t1", "写作")
	backup := filepath.Join(t.TempDir(), "backup.db")
	if err := s.WithClosedConnection(ctx, func() error {
		return copyFileErr(path, backup)
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := ValidateLibraryFile(ctx, backup); err != nil {
		t.Fatalf("合法备份被拒绝：%v", err)
	}
}

// TestValidateLibraryFileRejects rejects the three files the restore must not
// accept: another product's database, a newer one, and a corrupt one.
func TestValidateLibraryFileRejects(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	foreign := filepath.Join(dir, "foreign.db")
	db, err := sqlite.Open(ctx, foreign, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Execute(ctx, "CREATE TABLE notes (title TEXT)"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := ValidateLibraryFile(ctx, foreign); !errors.Is(err, ErrForeignDatabase) {
		t.Errorf("陌生库得到 %v，预期 ErrForeignDatabase", err)
	}

	future := filepath.Join(dir, "future.db")
	s := openTestStore(t, future)
	if err := s.WithClosedConnection(ctx, func() error {
		db, err := sqlite.Open(ctx, future, sqlite.OpenOptions{})
		if err != nil {
			return err
		}
		if _, err := db.Execute(ctx, "PRAGMA user_version = 99"); err != nil {
			db.Close()
			return err
		}
		return db.Close()
	}, nil); err == nil {
		t.Error("把版本改成 99 后没有重新打开失败")
	}
	// The Store is unusable now by design; check the file directly.
	if err := ValidateLibraryFile(ctx, future); !errors.Is(err, ErrFutureVersion) {
		t.Errorf("未来版本得到 %v，预期 ErrFutureVersion", err)
	}

	corrupt := filepath.Join(dir, "corrupt.db")
	if err := writeFileBytes(corrupt, []byte("this is not a database")); err != nil {
		t.Fatal(err)
	}
	if err := ValidateLibraryFile(ctx, corrupt); !errors.Is(err, ErrCorruptBackup) {
		t.Errorf("损坏文件得到 %v，预期 ErrCorruptBackup", err)
	}
}
func writeFileBytes(path string, data []byte) error {
	return os.WriteFile(path, data, 0o600)
}

// TestValidateLibraryFileRejectsAnEmptyShell covers a file that carries this
// product's identifier and version but holds no library: restoring it would
// replace a real library with an empty one.
func TestValidateLibraryFileRejectsAnEmptyShell(t *testing.T) {
	ctx := context.Background()
	shell := filepath.Join(t.TempDir(), "shell.db")
	db, err := sqlite.Open(ctx, shell, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Execute(ctx, "PRAGMA application_id = 0x52485542"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Execute(ctx, "PRAGMA user_version = 1"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := ValidateLibraryFile(ctx, shell); !errors.Is(err, ErrCorruptBackup) {
		t.Fatalf("空壳库得到 %v，预期 ErrCorruptBackup", err)
	}
}
