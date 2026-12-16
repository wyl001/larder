package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wyl001/larder/internal/domain"
)

func TestTrashSoftDeletesRestoresAndPurges(t *testing.T) {
	ctx := context.Background()
	s := openResourceStore(t)
	base := time.UnixMilli(1_700_000_000_000).UTC()
	if err := s.Access(ctx, func(db *Session) error {
		first, second := newResource(t, "a", "darwin:/tmp/a"), newResource(t, "b", "darwin:/tmp/b")
		first.CreatedAt, second.CreatedAt = base, base.Add(time.Second)
		for _, row := range []NewResource{first, second} {
			if err := db.InsertResource(row); err != nil {
				return err
			}
		}
		if err := db.InsertCollection(domain.Collection{ID: "c", Name: "集合", CreatedAt: base}); err != nil {
			return err
		}
		if err := db.InsertTag(domain.Tag{ID: "t", Name: "标签"}); err != nil {
			return err
		}
		if err := db.SetResourceCollections("a", []string{"c"}); err != nil {
			return err
		}
		if err := db.SetResourceTags("a", []string{"t"}); err != nil {
			return err
		}

		// Deleting only marks the record; the row, its note and its
		// associations are still there.
		deletedAt := base.Add(2 * time.Second)
		if err := db.DeleteResource("a", deletedAt); err != nil {
			return err
		}
		stored, err := db.Get("a")
		if err != nil {
			return err
		}
		if stored.DeletedAt == nil || !stored.DeletedAt.Equal(deletedAt) {
			t.Fatalf("删除时间不正确：%+v", stored.DeletedAt)
		}
		collections, err := db.CollectionsOf("a")
		if err != nil || len(collections) != 1 || collections[0].ID != "c" {
			t.Fatalf("删除丢了集合：%+v, %v", collections, err)
		}
		tags, err := db.TagsOf("a")
		if err != nil || len(tags) != 1 || tags[0].ID != "t" {
			t.Fatalf("删除丢了标签：%+v, %v", tags, err)
		}

		// The ordinary list hides it; the trash scope shows exactly it.
		list, _, err := db.SearchResources(domain.Query{Limit: 10})
		if err != nil {
			return err
		}
		if len(list) != 1 || list[0].ID != "b" {
			t.Fatalf("普通列表包含回收站记录：%+v", list)
		}
		trash, _, err := db.SearchResources(domain.Query{Scope: domain.ScopeTrash, Limit: 10})
		if err != nil {
			return err
		}
		if len(trash) != 1 || trash[0].ID != "a" {
			t.Fatalf("回收站列表不正确：%+v", trash)
		}

		// Restoring brings back the associations.
		if err := db.RestoreResource("a"); err != nil {
			return err
		}
		stored, err = db.Get("a")
		if err != nil {
			return err
		}
		if stored.DeletedAt != nil {
			t.Fatalf("恢复后仍在回收站：%+v", stored.DeletedAt)
		}
		collections, err = db.CollectionsOf("a")
		if err != nil || len(collections) != 1 {
			t.Fatalf("恢复后集合不正确：%+v, %v", collections, err)
		}

		// A record outside the bin cannot be purged, so the permanent delete
		// can only follow an explicit move to the bin.
		if err := db.PurgeResource("a"); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("永久删除未入回收站的记录得到 %v", err)
		}
		if err := db.DeleteResource("a", deletedAt); err != nil {
			return err
		}
		if err := db.PurgeResource("a"); err != nil {
			return err
		}
		if _, err := db.Get("a"); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("永久删除后仍能读到记录：%v", err)
		}
		collections, err = db.CollectionsOf("a")
		if err != nil || len(collections) != 0 {
			t.Errorf("永久删除后关联仍在：%+v, %v", collections, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTrashCountsAndMissingCountsIgnoreDeleted(t *testing.T) {
	ctx := context.Background()
	s := openResourceStore(t)
	now := time.UnixMilli(1_700_000_000_000).UTC()
	if err := s.Access(ctx, func(db *Session) error {
		for i, id := range []string{"a", "b", "c"} {
			row := newResource(t, id, "darwin:/tmp/"+id)
			row.CreatedAt = now
			if id == "b" {
				row.Status = domain.StatusMissing
			}
			if i == 2 {
				row.CreatedAt = now.Add(-domain.RecentWindow - time.Hour)
			}
			if err := db.InsertResource(row); err != nil {
				return err
			}
		}
		return db.DeleteResource("c", now)
	}); err != nil {
		t.Fatal(err)
	}
	var counts NavigationCounts
	if err := s.Access(ctx, func(db *Session) error {
		var err error
		counts, err = db.NavigationCounts(now.Add(time.Minute))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if counts.Total != 2 || counts.Trash != 1 || counts.Missing != 1 {
		t.Errorf("计数不正确：%+v", counts)
	}
	if counts.RecentAdded != 2 {
		t.Errorf("最近收藏计数 %d，预期 2（回收站中的旧记录不算）", counts.RecentAdded)
	}
	if counts.ByType["FILE"] != 2 {
		t.Errorf("类型计数含回收站记录：%+v", counts.ByType)
	}
}

func TestTrashPagesWithoutRepetition(t *testing.T) {
	ctx := context.Background()
	s := openResourceStore(t)
	base := time.UnixMilli(1_700_000_000_000).UTC()
	if err := s.Access(ctx, func(db *Session) error {
		for i := range 5 {
			id := string(rune('a' + i))
			row := newResource(t, id, "darwin:/tmp/"+id)
			row.CreatedAt = base.Add(time.Duration(i) * time.Second)
			if err := db.InsertResource(row); err != nil {
				return err
			}
			if err := db.DeleteResource(id, base.Add(10*time.Second)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var seen []string
	var cursor *domain.Cursor
	if err := s.Access(ctx, func(db *Session) error {
		for page := 0; page < 3; page++ {
			list, more, err := db.SearchResources(domain.Query{Scope: domain.ScopeTrash, After: cursor, Limit: 2})
			if err != nil {
				return err
			}
			for _, row := range list {
				seen = append(seen, row.ID)
			}
			if page < 2 {
				if !more || len(list) != 2 {
					t.Fatalf("第 %d 页返回 %d 条，more=%v", page+1, len(list), more)
				}
				next := domain.CursorOf(list[len(list)-1])
				cursor = &next
			} else if more || len(list) != 1 {
				t.Fatalf("最后一页返回 %d 条，more=%v", len(list), more)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	want := []string{"e", "d", "c", "b", "a"}
	if len(seen) != len(want) {
		t.Fatalf("分页结果 %v，预期 %v", seen, want)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("分页结果 %v，预期 %v", seen, want)
		}
	}
}

func TestPurgeDeletedEmptiesOnlyTheBin(t *testing.T) {
	ctx := context.Background()
	s := openResourceStore(t)
	base := time.UnixMilli(1_700_000_000_000).UTC()
	if err := s.Access(ctx, func(db *Session) error {
		for _, id := range []string{"keep", "gone", "also-gone"} {
			if err := db.InsertResource(newResource(t, id, "darwin:/tmp/"+id)); err != nil {
				return err
			}
		}
		if err := db.DeleteResource("gone", base); err != nil {
			return err
		}
		removed, err := db.PurgeDeleted()
		if err != nil {
			return err
		}
		if removed != 1 {
			t.Errorf("清空回收站删除 %d 条，预期 1", removed)
		}
		list, _, err := db.SearchResources(domain.Query{Limit: 10})
		if err != nil {
			return err
		}
		if len(list) != 2 {
			t.Errorf("清空回收站影响了未删除记录：%+v", list)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
