package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/store"
)

func TestSearchFindsEveryStoredField(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	// The directory name holds a word that appears nowhere else, so the path
	// case cannot pass on the name alone.
	folder := filepath.Join(dir, "独有目录词")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	path := draftFile(t, folder, "会议 记录.txt")
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path, Note: "季度预算"})
	if err != nil {
		t.Fatal(err)
	}
	web, err := lib.Save(ctx, Draft{Type: domain.TypeURL, URL: "https://example.com/report"})
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		keyword string
		field   string
		want    string
	}{
		{"会议", "名称", saved.Resource.ID},
		{"独有目录词", "文件路径", saved.Resource.ID},
		{"季度预算", "备注", saved.Resource.ID},
		{"https://example.com/report", "网址", web.Resource.ID},
		{"REPORT", "大小写折叠后的网址", web.Resource.ID},
	}
	for _, tc := range cases {
		page, err := lib.Search(ctx, domain.Query{Keyword: tc.keyword, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Resources) != 1 || page.Resources[0].ID != tc.want {
			t.Errorf("按%s搜索 %q 得到 %+v，预期 %s", tc.field, tc.keyword, page.Resources, tc.want)
		}
	}
}

func TestSearchTrimsAndDoesNotDependOnCase(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: draftFile(t, dir, "Quarterly-Report.txt")})
	if err != nil {
		t.Fatal(err)
	}
	for _, keyword := range []string{"  quarterly  ", "QUARTERLY", "Quarterly-Report"} {
		page, err := lib.Search(ctx, domain.Query{Keyword: keyword, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Resources) != 1 || page.Resources[0].ID != saved.Resource.ID {
			t.Errorf("关键词 %q 得到 %+v，预期 %s", keyword, page.Resources, saved.Resource.ID)
		}
	}
	page, err := lib.Search(ctx, domain.Query{Keyword: "   ", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Resources) != 1 {
		t.Errorf("只有空格的搜索应等于不筛选：%+v", page.Resources)
	}
}

func TestSearchKeepsDirectCollectionMembersAndOneRow(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	parent, err := lib.CreateCollection(ctx, "", "资料")
	if err != nil {
		t.Fatal(err)
	}
	child, err := lib.CreateCollection(ctx, parent.ID, "子集")
	if err != nil {
		t.Fatal(err)
	}
	both, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: draftFile(t, dir, "双归属.txt")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: draftFile(t, dir, "子集内.txt")}); err != nil {
		t.Fatal(err)
	}
	if err := lib.SetResourceCollections(ctx, both.Resource.ID, []string{parent.ID, child.ID}); err != nil {
		t.Fatal(err)
	}
	// Both collections contain the same record: a keyword search in either
	// returns it once, and the parent does not pick up the child's members.
	for _, collection := range []domain.Collection{parent, child} {
		page, err := lib.Search(ctx, domain.Query{Keyword: "双归属", CollectionID: collection.ID, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Resources) != 1 || page.Resources[0].ID != both.Resource.ID {
			t.Errorf("集合 %s 的结果不正确：%+v", collection.Name, page.Resources)
		}
	}
	page, err := lib.Search(ctx, domain.Query{CollectionID: parent.ID, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Resources) != 1 || page.Resources[0].ID != both.Resource.ID {
		t.Errorf("父集合包含了子集合成员：%+v", page.Resources)
	}
}

func TestSearchReflectsEditsDeletesAndRelocation(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	path := draftFile(t, dir, "原名.txt")
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path, Name: "改前标题", Note: "旧备注"})
	if err != nil {
		t.Fatal(err)
	}
	id := saved.Resource.ID

	// An edit changes what the keyword finds.
	if _, err := lib.Edit(ctx, id, "改后标题", "新备注"); err != nil {
		t.Fatal(err)
	}
	// The old title appears in the record's own path as well, so it must not
	// be searchable any more; the check uses the title alone.
	if page, err := lib.Search(ctx, domain.Query{Keyword: "改前标题", Limit: 10}); err != nil {
		t.Fatal(err)
	} else if len(page.Resources) != 0 {
		t.Errorf("旧标题仍能搜到：%+v", page.Resources)
	}
	if page, err := lib.Search(ctx, domain.Query{Keyword: "改后标题", Limit: 10}); err != nil {
		t.Fatal(err)
	} else if len(page.Resources) != 1 || page.Resources[0].ID != id {
		t.Errorf("新标题搜不到：%+v", page.Resources)
	}

	// Relocating rewrites both the reference and the search text.
	moved := draftFile(t, dir, "新位置.txt")
	if _, err := lib.Relocate(ctx, id, moved); err != nil {
		t.Fatal(err)
	}
	if page, err := lib.Search(ctx, domain.Query{Keyword: "原名.txt", Limit: 10}); err != nil {
		t.Fatal(err)
	} else if len(page.Resources) != 0 {
		t.Errorf("重新定位后旧文件名仍能搜到：%+v", page.Resources)
	}
	if page, err := lib.Search(ctx, domain.Query{Keyword: "新位置", Limit: 10}); err != nil {
		t.Fatal(err)
	} else if len(page.Resources) != 1 || page.Resources[0].ID != id {
		t.Errorf("重新定位后新路径搜不到：%+v", page.Resources)
	}

	// Deleting removes the record from results.
	if err := lib.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	if page, err := lib.Search(ctx, domain.Query{Keyword: "新位置", Limit: 10}); err != nil {
		t.Fatal(err)
	} else if len(page.Resources) != 0 {
		t.Errorf("删除后仍能搜到：%+v", page.Resources)
	}
}

func TestSearchPagesAndReportsMore(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	for i := range 3 {
		if _, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: draftFile(t, dir, "分页"+string(rune('甲'+i))+".txt")}); err != nil {
			t.Fatal(err)
		}
	}
	first, err := lib.Search(ctx, domain.Query{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Resources) != 2 || !first.More || first.Next == nil {
		t.Fatalf("第一页不正确：%d 条，more=%v，next=%v", len(first.Resources), first.More, first.Next)
	}
	second, err := lib.Search(ctx, domain.Query{Limit: 2, After: first.Next})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Resources) != 1 || second.More {
		t.Fatalf("第二页不正确：%d 条，more=%v", len(second.Resources), second.More)
	}
	seen := map[string]bool{}
	for _, resource := range append(first.Resources, second.Resources...) {
		if seen[resource.ID] {
			t.Errorf("分页重复了记录 %s", resource.ID)
		}
		seen[resource.ID] = true
	}
	if len(seen) != 3 {
		t.Errorf("分页共得到 %d 条，预期 3", len(seen))
	}
}

func TestSearchRefusesUnknownCursor(t *testing.T) {
	ctx := context.Background()
	lib, _ := newLibrary(t)
	_, err := lib.Search(ctx, domain.Query{After: &domain.Cursor{ID: "x"}})
	if !errors.Is(err, domain.ErrInvalidQuery) {
		t.Errorf("不完整游标得到 %v，预期查询无效", err)
	}
}

func TestSearchOnClosedLibraryReportsClosed(t *testing.T) {
	ctx := context.Background()
	database, err := store.Open(ctx, filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	lib := New(database)
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Search(ctx, domain.Query{}); err == nil {
		t.Fatal("关闭后的搜索成功了")
	}
}

// TestBackfillSearchTextFixesRowsWrittenWithoutIt is the stage 04 leftover: a
// row stored before every write path maintained the search text can be found
// by its note again after the backfill, and a second run writes nothing.
func TestBackfillSearchTextFixesRowsWrittenWithoutIt(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	path := draftFile(t, dir, "旧 记录.txt")
	result, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path, Name: "旧记录", Note: "需要重建的备注"})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate the old shape: the row has no search text at all.
	if err := lib.database.Access(ctx, func(session *store.Session) error {
		_, err := session.Execute("UPDATE resources SET search_text = '' WHERE id = ?1", result.Resource.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	page, err := lib.Search(ctx, domain.Query{Keyword: "重建的备注"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Resources) != 0 {
		t.Fatalf("缺少搜索文本的记录仍被搜到 %d 条", len(page.Resources))
	}
	rewritten, err := lib.BackfillSearchText(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rewritten != 1 {
		t.Fatalf("重建了 %d 条，预期 1", rewritten)
	}
	page, err = lib.Search(ctx, domain.Query{Keyword: "重建的备注"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Resources) != 1 || page.Resources[0].ID != result.Resource.ID {
		t.Fatalf("重建后按备注搜到 %d 条", len(page.Resources))
	}
	again, err := lib.BackfillSearchText(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if again != 0 {
		t.Fatalf("第二次重建又写了 %d 条", again)
	}
}
