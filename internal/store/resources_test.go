package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/wyl001/larder/internal/domain"
)

func openResourceStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "library.db"))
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

func newResource(t *testing.T, id, key string) NewResource {
	t.Helper()
	now := time.UnixMilli(1_700_000_000_000).UTC()
	return NewResource{
		Resource: domain.Resource{
			ID:        id,
			Type:      domain.TypeFile,
			Name:      "名称 " + id,
			URI:       "file:///tmp/" + id,
			Status:    domain.StatusUnknown,
			CreatedAt: now,
			UpdatedAt: now,
		},
		ReferenceKey:   key,
		SourcePlatform: "darwin",
		Metadata:       `{"extension":".txt"}`,
		SearchText:     "名称 " + id,
	}
}

func TestInsertMapsUniqueConflictToDomainError(t *testing.T) {
	ctx := context.Background()
	s := openResourceStore(t)
	if err := s.Access(ctx, func(db *Session) error {
		if err := db.InsertResource(newResource(t, "a", "darwin:/tmp/a")); err != nil {
			return err
		}
		err := db.InsertResource(newResource(t, "b", "darwin:/tmp/a"))
		if !errors.Is(err, domain.ErrConflict) {
			t.Errorf("重复引用得到 %v，预期冲突", err)
		}
		// The failed insert must leave exactly the first record, with its
		// metadata and search text as written.
		rows, err := db.Query("SELECT count(*), max(metadata), max(search_text) FROM resources")
		if err != nil {
			return err
		}
		if rows.Values[0][0] != int64(1) || rows.Values[0][1] != `{"extension":".txt"}` || rows.Values[0][2] != "名称 a" {
			t.Errorf("插入冲突后数据不正确：%v", rows.Values)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateStatusOnlyAppliesToTheSameVersion(t *testing.T) {
	ctx := context.Background()
	s := openResourceStore(t)
	base := time.UnixMilli(1_700_000_000_000).UTC()
	resource := newResource(t, "a", "darwin:/tmp/a")
	resource.CreatedAt, resource.UpdatedAt = base, base

	if err := s.Access(ctx, func(db *Session) error {
		if err := db.InsertResource(resource); err != nil {
			return err
		}
		// A check made for this version applies.
		applied, err := db.UpdateStatus("a", resource.URI, base, domain.StatusMissing, base.Add(time.Second))
		if err != nil || !applied {
			return err
		}
		// The same check, repeated for the old version, no longer applies:
		// the record now carries a newer check time but the same updated_at,
		// so make a real edit to move the version and try again.
		updated := base.Add(2 * time.Second)
		if err := db.UpdateDetails("a", "新名", "备注", updated, "新名"); err != nil {
			return err
		}
		applied, err = db.UpdateStatus("a", resource.URI, base, domain.StatusActive, base.Add(3*time.Second))
		if err != nil {
			return err
		}
		if applied {
			t.Error("旧版本的刷新结果被接受")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRelocateKeepsIdentityAndReportsStaleReference(t *testing.T) {
	ctx := context.Background()
	s := openResourceStore(t)
	base := time.UnixMilli(1_700_000_000_000).UTC()
	first, second := newResource(t, "a", "darwin:/tmp/a"), newResource(t, "b", "darwin:/tmp/b")
	first.CreatedAt, first.UpdatedAt = base, base
	second.CreatedAt, second.UpdatedAt = base, base

	if err := s.Access(ctx, func(db *Session) error {
		if err := db.InsertResource(first); err != nil {
			return err
		}
		if err := db.InsertResource(second); err != nil {
			return err
		}
		// Relocating onto a reference another record holds is a conflict.
		if err := db.Relocate("a", first.URI, second.URI, second.ReferenceKey, "darwin", "名称 a", base, base); !errors.Is(err, domain.ErrConflict) {
			t.Errorf("占用引用得到 %v，预期冲突", err)
		}
		// Relocating a record whose reference changed under the caller is
		// refused instead of overwriting the newer reference.
		if err := db.Relocate("b", "/tmp/stale", "file:///tmp/c", "darwin:/tmp/c", "darwin", "名称 b", base, base); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("陈旧引用得到 %v，预期未找到", err)
		}
		// A valid move keeps the identity and carries the check time.
		checked := base.Add(time.Second)
		if err := db.Relocate("b", second.URI, "file:///tmp/d", "darwin:/tmp/d", "darwin", "名称 b /tmp/d", checked, checked); err != nil {
			return err
		}
		moved, err := db.Get("b")
		if err != nil {
			return err
		}
		if moved.ID != "b" || moved.Name != second.Name || moved.Status != domain.StatusActive {
			t.Errorf("移动后记录不正确：%+v", moved)
		}
		if moved.CheckedAt == nil || !moved.CheckedAt.Equal(checked) {
			t.Errorf("检查时间不正确：%v", moved.CheckedAt)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestDecodeResourceRejectsShortRow(t *testing.T) {
	if _, err := decodeResource([]any{"only"}); err == nil {
		t.Error("列数不足的行被接受")
	}
}

func TestListIsBoundedAndNewestFirst(t *testing.T) {
	ctx := context.Background()
	s := openResourceStore(t)
	base := time.UnixMilli(1_700_000_000_000).UTC()
	if err := s.Access(ctx, func(db *Session) error {
		for i := range 5 {
			r := newResource(t, string(rune('a'+i)), "darwin:/tmp/"+string(rune('a'+i)))
			r.CreatedAt = base.Add(time.Duration(i) * time.Second)
			r.UpdatedAt = r.CreatedAt
			if err := db.InsertResource(r); err != nil {
				return err
			}
		}
		list, more, err := db.SearchResources(domain.Query{Limit: 2})
		if err != nil {
			return err
		}
		if len(list) != 2 || !more {
			t.Fatalf("分页返回 %d 条，more=%v", len(list), more)
		}
		if list[0].ID != "e" || list[1].ID != "d" {
			t.Errorf("顺序不正确：%s, %s", list[0].ID, list[1].ID)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
