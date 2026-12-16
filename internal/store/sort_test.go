package store

import (
	"context"
	"testing"
	"time"

	"github.com/wyl001/larder/internal/domain"
)

// TestSortsPageWithoutRepetitionOrLoss walks every order in small pages,
// including a filter, and checks the concatenation against one full read: no
// row may appear twice and none may be skipped.
func TestSortsPageWithoutRepetitionOrLoss(t *testing.T) {
	ctx := context.Background()
	s := openResourceStore(t)
	base := time.UnixMilli(1_700_000_000_000).UTC()
	type row struct {
		id, name string
		opened   *time.Time
		tagged   bool
	}
	opened := func(d time.Duration) *time.Time {
		at := base.Add(d)
		return &at
	}
	rows := []row{
		{"a", "delta", opened(3 * time.Second), true},
		{"b", "Alpha", nil, false},
		{"c", "charlie", opened(9 * time.Second), true},
		{"d", "Bravo", opened(1 * time.Second), false},
		{"e", "echo", nil, true},
		{"f", "apple", opened(5 * time.Second), false},
	}
	if err := s.Access(ctx, func(db *Session) error {
		if err := db.InsertTag(domain.Tag{ID: "t", Name: "标记"}); err != nil {
			return err
		}
		for i, item := range rows {
			resource := newResource(t, item.id, "darwin:/tmp/"+item.id)
			resource.Name = item.name
			resource.SearchText = item.name
			resource.CreatedAt = base.Add(time.Duration(i) * time.Second)
			resource.UpdatedAt = resource.CreatedAt
			if err := db.InsertResource(resource); err != nil {
				return err
			}
			if item.opened != nil {
				if err := db.MarkOpened(item.id, *item.opened); err != nil {
					return err
				}
			}
			if item.tagged {
				if err := db.SetResourceTags(item.id, []string{"t"}); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	sorts := []domain.Sort{domain.SortAdded, domain.SortOpened, domain.SortName}
	for _, sort := range sorts {
		for _, tag := range []string{"", "t"} {
			name := string(sort)
			if name == "" {
				name = "added"
			}
			name += "/tag=" + tag
			t.Run(name, func(t *testing.T) {
				full := readAll(t, s, domain.Query{Sort: sort, TagID: tag, Limit: 100})
				var walked []string
				var cursor *domain.Cursor
				for page := 0; page < 10; page++ {
					list, more := searchPage(t, s, domain.Query{Sort: sort, TagID: tag, After: cursor, Limit: 2})
					for _, resource := range list {
						walked = append(walked, resource.ID)
					}
					if !more {
						break
					}
					next := domain.CursorFor(list[len(list)-1], sort)
					cursor = &next
				}
				if len(walked) != len(full) {
					t.Fatalf("分页得到 %v，完整读取 %v", walked, full)
				}
				for i := range full {
					if walked[i] != full[i] {
						t.Fatalf("分页得到 %v，完整读取 %v", walked, full)
					}
				}
			})
		}
	}
}

// readAll reads every row of a query in one page, for comparison.
func readAll(t *testing.T, s *Store, query domain.Query) []string {
	t.Helper()
	list, more := searchPage(t, s, query)
	if more {
		t.Fatalf("完整读取仍有更多行：%d", len(list))
	}
	ids := make([]string, 0, len(list))
	for _, resource := range list {
		ids = append(ids, resource.ID)
	}
	return ids
}

// searchPage reads one page through a fresh Access callback.
func searchPage(t *testing.T, s *Store, query domain.Query) ([]domain.Resource, bool) {
	t.Helper()
	var list []domain.Resource
	var more bool
	err := s.Access(context.Background(), func(db *Session) error {
		var err error
		list, more, err = db.SearchResources(query)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return list, more
}

func TestSortOrdersAreStable(t *testing.T) {
	ctx := context.Background()
	s := openResourceStore(t)
	base := time.UnixMilli(1_700_000_000_000).UTC()
	if err := s.Access(ctx, func(db *Session) error {
		names := []string{"banana", "Apple", "cherry", "apple"}
		for i, name := range names {
			resource := newResource(t, string(rune('a'+i)), "darwin:/tmp/"+string(rune('a'+i)))
			resource.Name = name
			resource.CreatedAt = base.Add(time.Duration(i) * time.Second)
			if err := db.InsertResource(resource); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	byName := readAll(t, s, domain.Query{Sort: domain.SortName, Limit: 100})
	// ASCII case folds, so names equal under NOCASE fall back to newest saved
	// first: apple(3s) before Apple(1s), then banana(0s), cherry(2s).
	want := []string{"d", "b", "a", "c"}
	if len(byName) != len(want) {
		t.Fatalf("名称排序 %v", byName)
	}
	for i := range want {
		if byName[i] != want[i] {
			t.Fatalf("名称排序 %v，预期 %v", byName, want)
		}
	}
}

func TestScopesNarrowTheSameQuery(t *testing.T) {
	ctx := context.Background()
	s := openResourceStore(t)
	base := time.UnixMilli(1_700_000_000_000).UTC()
	now := base.Add(time.Hour)
	if err := s.Access(ctx, func(db *Session) error {
		recent := newResource(t, "recent", "darwin:/tmp/recent")
		recent.CreatedAt = now.Add(-time.Hour)
		old := newResource(t, "old", "darwin:/tmp/old")
		old.CreatedAt = now.Add(-domain.RecentWindow - time.Hour)
		old.Status = domain.StatusMissing
		for _, resource := range []NewResource{recent, old} {
			if err := db.InsertResource(resource); err != nil {
				return err
			}
		}
		if err := db.MarkOpened("old", now.Add(-time.Minute)); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	check := func(scope domain.Scope, want []string) {
		t.Helper()
		got := readAll(t, s, domain.Query{Scope: scope, Since: now.Add(-domain.RecentWindow).UnixMilli(), Limit: 100})
		if len(got) != len(want) {
			t.Fatalf("范围 %s 得到 %v，预期 %v", scope, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("范围 %s 得到 %v，预期 %v", scope, got, want)
			}
		}
	}
	check(domain.ScopeRecentAdded, []string{"recent"})
	check(domain.ScopeRecentOpened, []string{"old"})
	check(domain.ScopeMissing, []string{"old"})
}
