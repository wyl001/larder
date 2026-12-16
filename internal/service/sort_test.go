package service

import (
	"context"
	"testing"
	"time"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/store"
)

func TestCommonViewsUseTheServiceClockAndStayPageable(t *testing.T) {
	ctx := context.Background()
	lib, _ := newLibrary(t)
	fixed := time.UnixMilli(1_700_000_000_000).UTC()
	lib.now = func() time.Time { return fixed }
	first, err := lib.Save(ctx, Draft{Type: domain.TypeURL, URL: "https://example.com/a", Name: "Bravo"})
	if err != nil {
		t.Fatal(err)
	}
	lib.now = func() time.Time { return fixed.Add(domain.RecentWindow + time.Hour) }
	second, err := lib.Save(ctx, Draft{Type: domain.TypeURL, URL: "https://example.com/b", Name: "alpha"})
	if err != nil {
		t.Fatal(err)
	}

	// 最近收藏 looks back exactly one RecentWindow from the service's clock.
	recent, err := lib.Search(ctx, domain.Query{Scope: domain.ScopeRecentAdded})
	if err != nil {
		t.Fatal(err)
	}
	if len(recent.Resources) != 1 || recent.Resources[0].ID != second.Resource.ID {
		t.Fatalf("最近收藏列表不正确：%+v", recent.Resources)
	}

	// 最近访问 is ordered by the last access time.
	opened := fixed.Add(2 * time.Hour)
	if err := lib.database.Access(ctx, func(session *store.Session) error {
		return session.MarkOpened(first.Resource.ID, opened)
	}); err != nil {
		t.Fatal(err)
	}
	visited, err := lib.Search(ctx, domain.Query{Scope: domain.ScopeRecentOpened, Sort: domain.SortOpened})
	if err != nil {
		t.Fatal(err)
	}
	if len(visited.Resources) != 1 || visited.Resources[0].ID != first.Resource.ID {
		t.Fatalf("最近访问列表不正确：%+v", visited.Resources)
	}

	// 失效文件 collects exactly the records whose check found no path.
	if err := lib.database.Access(ctx, func(session *store.Session) error {
		applied, err := session.UpdateStatus(second.Resource.ID, second.Resource.URI, second.Resource.UpdatedAt,
			domain.StatusMissing, fixed.Add(3*time.Hour))
		if err != nil {
			return err
		}
		if !applied {
			t.Fatal("状态更新没有应用")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	missing, err := lib.Search(ctx, domain.Query{Scope: domain.ScopeMissing})
	if err != nil {
		t.Fatal(err)
	}
	if len(missing.Resources) != 1 || missing.Resources[0].ID != second.Resource.ID {
		t.Fatalf("失效文件列表不正确：%+v", missing.Resources)
	}

	// A named order pages through the service the same way the window does.
	query := domain.Query{Sort: domain.SortName, Limit: 1}
	var seen []string
	for page := 0; page < 5; page++ {
		read, err := lib.Search(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		for _, resource := range read.Resources {
			seen = append(seen, resource.Name)
		}
		if !read.More {
			break
		}
		if read.Next == nil {
			t.Fatal("还有更多行却没有下一页游标")
		}
		query.After = read.Next
	}
	if len(seen) != 2 || seen[0] != "alpha" || seen[1] != "Bravo" {
		t.Fatalf("名称排序分页结果 %v，预期 [alpha Bravo]", seen)
	}
}
