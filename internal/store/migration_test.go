package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/wyl001/larder/internal/domain"

	"github.com/egoist/mygo/plugins/sqlite"
)

// TestVersionOneLibraryMigratesAndKeepsItsRecords opens a library written by
// the previous schema and checks that it gains the recycle-bin column without
// losing a row, so an existing library keeps working after the upgrade.
func TestVersionOneLibraryMigratesAndKeepsItsRecords(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "library.db")
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	script, err := migrationScript(1)
	if err != nil {
		t.Fatal(err)
	}
	if err := applyMigration(ctx, db, 1, script); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Execute(ctx, `INSERT INTO resources
		(id,type,name,uri,source_platform,reference_key,created_at,updated_at)
		VALUES ('old','FILE','旧记录','file:///tmp/old','darwin','darwin:/tmp/old',?,?)`,
		time.Now().UnixMilli(), time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	s := openTestStore(t, path)
	if err := s.Access(ctx, func(session *Session) error {
		resource, err := session.Get("old")
		if err != nil {
			return err
		}
		if resource.Name != "旧记录" || resource.DeletedAt != nil {
			t.Errorf("迁移后的记录不正确：%+v", resource)
		}
		if err := session.DeleteResource("old", time.Now()); err != nil {
			return err
		}
		list, _, err := session.SearchResources(domain.Query{Scope: domain.ScopeTrash, Limit: 10})
		if err != nil {
			return err
		}
		if len(list) != 1 || list[0].ID != "old" {
			t.Errorf("迁移后的回收站不正确：%+v", list)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// The file now reports the current schema version.
	db, err = sqlite.Open(ctx, path, sqlite.OpenOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	version, err := integer(ctx, db, "PRAGMA user_version")
	if err != nil || version != schemaVersion {
		t.Errorf("版本为 %d，预期 %d：%v", version, schemaVersion, err)
	}
}
