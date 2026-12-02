package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wyl001/larder/internal/domain"
)

// seedSearch writes resources with a chosen search text and the filters a
// test needs, returning their identifiers in insertion order.
func seedSearch(t *testing.T, base time.Time, rows []NewResource) *Store {
	t.Helper()
	s := openResourceStore(t)
	if err := s.Access(context.Background(), func(db *Session) error {
		for _, row := range rows {
			if err := db.InsertResource(row); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return s
}

func searchRow(id, text string, at time.Time) NewResource {
	return NewResource{
		Resource: domain.Resource{
			ID:        id,
			Type:      domain.TypeFile,
			Name:      "名称 " + id,
			URI:       "file:///tmp/" + id,
			Status:    domain.StatusUnknown,
			CreatedAt: at,
			UpdatedAt: at,
		},
		ReferenceKey: "darwin:/tmp/" + id,
		SearchText:   text,
	}
}

func TestSearchMatchesKeywordLiterally(t *testing.T) {
	ctx := context.Background()
	base := time.UnixMilli(1_700_000_000_000).UTC()
	s := seedSearch(t, base, []NewResource{
		searchRow("percent", "完成 100% 报告 /tmp/percent", base),
		searchRow("underscore", "计划 a_b 表 /tmp/underscore", base.Add(time.Second)),
		searchRow("bang", "注意!这里 /tmp/bang", base.Add(2*time.Second)),
		searchRow("chinese", "会议记录 2024 /tmp/chinese", base.Add(3*time.Second)),
	})
	cases := []struct {
		name    string
		keyword string
		want    []string
	}{
		{"百分号按字面匹配", "100%", []string{"percent"}},
		{"下划线按字面匹配", "a_b", []string{"underscore"}},
		{"非字母数字按字面匹配", "注意!", []string{"bang"}},
		{"中文匹配", "会议", []string{"chinese"}},
		{"未命中", "不存在的词", nil},
		{"空关键词返回全部", "", []string{"chinese", "bang", "underscore", "percent"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := s.Access(ctx, func(db *Session) error {
				list, _, err := db.SearchResources(domain.Query{Keyword: tc.keyword, Limit: 50})
				if err != nil {
					return err
				}
				got := make([]string, 0, len(list))
				for _, r := range list {
					got = append(got, r.ID)
				}
				if len(got) != len(tc.want) {
					t.Fatalf("得到 %v，预期 %v", got, tc.want)
				}
				for i := range got {
					if got[i] != tc.want[i] {
						t.Fatalf("得到 %v，预期 %v", got, tc.want)
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSearchCombinesFiltersAndMatchesDirectMembers(t *testing.T) {
	ctx := context.Background()
	base := time.UnixMilli(1_700_000_000_000).UTC()
	s := openResourceStore(t)
	if err := s.Access(ctx, func(db *Session) error {
		parent := domain.Collection{ID: "c-parent", Name: "父", CreatedAt: base}
		child := domain.Collection{ID: "c-child", Name: "子", ParentID: parent.ID, CreatedAt: base}
		if err := db.InsertCollection(parent); err != nil {
			return err
		}
		if err := db.InsertCollection(child); err != nil {
			return err
		}
		if err := db.InsertTag(domain.Tag{ID: "t-work", Name: "工作"}); err != nil {
			return err
		}
		rows := []NewResource{
			searchRow("both", "会议 alpha", base),
			searchRow("parent-only", "会议 beta", base.Add(time.Second)),
			searchRow("child-only", "会议 gamma", base.Add(2*time.Second)),
			searchRow("url", "alpha 网址", base.Add(3*time.Second)),
			searchRow("untagged", "会议 delta", base.Add(4*time.Second)),
		}
		rows[3].Type = domain.TypeURL
		rows[3].URI = "https://example.com/alpha"
		rows[3].SearchText = "alpha 网址 https://example.com/alpha"
		for _, row := range rows {
			if err := db.InsertResource(row); err != nil {
				return err
			}
		}
		// "both" is a direct member of the parent and carries the tag; the
		// child member must not appear under the parent.
		if err := db.SetResourceCollections("both", []string{parent.ID}); err != nil {
			return err
		}
		if err := db.SetResourceCollections("child-only", []string{child.ID}); err != nil {
			return err
		}
		if err := db.SetResourceCollections("parent-only", []string{parent.ID}); err != nil {
			return err
		}
		if err := db.SetResourceTags("both", []string{"t-work"}); err != nil {
			return err
		}
		return db.SetResourceTags("untagged", []string{"t-work"})
	}); err != nil {
		t.Fatal(err)
	}

	check := func(name string, query domain.Query, want []string) {
		t.Helper()
		query.Limit = 50
		if err := s.Access(ctx, func(db *Session) error {
			list, _, err := db.SearchResources(query)
			if err != nil {
				return err
			}
			got := make([]string, 0, len(list))
			for _, r := range list {
				got = append(got, r.ID)
			}
			if len(got) != len(want) {
				t.Fatalf("%s：得到 %v，预期 %v", name, got, want)
			}
			for i := range got {
				if got[i] != want[i] {
					t.Fatalf("%s：得到 %v，预期 %v", name, got, want)
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	check("关键词加集合只含直接成员", domain.Query{Keyword: "会议", CollectionID: "c-parent"}, []string{"parent-only", "both"})
	check("关键词加标签", domain.Query{Keyword: "会议", TagID: "t-work"}, []string{"untagged", "both"})
	check("关键词加类型", domain.Query{Keyword: "alpha", Type: domain.TypeURL}, []string{"url"})
	check("四个条件取交集", domain.Query{Keyword: "会议", Type: domain.TypeFile, CollectionID: "c-parent", TagID: "t-work"}, []string{"both"})
	check("未设置的条件不缩小结果", domain.Query{CollectionID: "c-child"}, []string{"child-only"})
}

func TestSearchPagesByCursorWithoutRepetition(t *testing.T) {
	ctx := context.Background()
	base := time.UnixMilli(1_700_000_000_000).UTC()
	s := openResourceStore(t)
	if err := s.Access(ctx, func(db *Session) error {
		for i := range 5 {
			row := searchRow(string(rune('a'+i)), "分页", base.Add(time.Duration(i)*time.Second))
			if err := db.InsertResource(row); err != nil {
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
		query := domain.Query{Keyword: "分页", Limit: 2}
		for page := 0; page < 3; page++ {
			query.After = cursor
			list, more, err := db.SearchResources(query)
			if err != nil {
				return err
			}
			for _, r := range list {
				seen = append(seen, r.ID)
			}
			if page < 2 {
				if !more || len(list) != 2 {
					t.Fatalf("第 %d 页返回 %d 条，more=%v", page+1, len(list), more)
				}
				next := domain.CursorOf(list[len(list)-1])
				cursor = &next
				if page == 0 {
					// A record written at the top between pages must not
					// repeat or skip a row of the next page.
					fresh := searchRow("fresh", "分页", base.Add(time.Hour))
					if err := db.InsertResource(fresh); err != nil {
						return err
					}
				}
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

func TestSearchRefusesIncompleteCursor(t *testing.T) {
	ctx := context.Background()
	s := openResourceStore(t)
	if err := s.Access(ctx, func(db *Session) error {
		for _, cursor := range []*domain.Cursor{{ID: "a"}, {CreatedAt: 1}} {
			if _, _, err := db.SearchResources(domain.Query{After: cursor}); !errors.Is(err, domain.ErrInvalidQuery) {
				t.Errorf("游标 %+v 得到 %v，预期查询无效", cursor, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRelocateRewritesSearchText(t *testing.T) {
	ctx := context.Background()
	base := time.UnixMilli(1_700_000_000_000).UTC()
	s := seedSearch(t, base, []NewResource{
		searchRow("moved", "旧路径 /tmp/old", base),
	})
	checked := base.Add(time.Second)
	if err := s.Access(ctx, func(db *Session) error {
		if err := db.Relocate("moved", "file:///tmp/moved", "file:///tmp/new", "darwin:/tmp/new", "darwin", "新路径 /tmp/new", checked, checked); err != nil {
			return err
		}
		if list, _, err := db.SearchResources(domain.Query{Keyword: "旧路径", Limit: 10}); err != nil {
			return err
		} else if len(list) != 0 {
			t.Errorf("旧路径仍能搜到：%+v", list)
		}
		if list, _, err := db.SearchResources(domain.Query{Keyword: "/tmp/new", Limit: 10}); err != nil {
			return err
		} else if len(list) != 1 || list[0].ID != "moved" {
			t.Errorf("新路径搜不到：%+v", list)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
