package service

import (
	"context"
	"testing"

	"github.com/wyl001/larder/internal/domain"
)

func TestNavigationSnapshotIncludesTreeTagsAndDirectCounts(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	root, err := lib.CreateCollection(ctx, "", "资料")
	if err != nil {
		t.Fatal(err)
	}
	child, err := lib.CreateCollection(ctx, root.ID, "文档")
	if err != nil {
		t.Fatal(err)
	}
	file, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: draftFile(t, dir, "甲.txt")})
	if err != nil {
		t.Fatal(err)
	}
	image, err := lib.Save(ctx, Draft{Type: domain.TypeImage, Path: draftFile(t, dir, "乙.png")})
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.SetResourceCollections(ctx, file.Resource.ID, []string{root.ID}); err != nil {
		t.Fatal(err)
	}
	if err := lib.SetResourceCollections(ctx, image.Resource.ID, []string{child.ID}); err != nil {
		t.Fatal(err)
	}
	tag, _, err := lib.CreateTag(ctx, "重要")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lib.SetResourceTags(ctx, image.Resource.ID, []string{tag.Name}); err != nil {
		t.Fatal(err)
	}

	navigation, err := lib.Navigation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(navigation.Collections) != 1 || len(navigation.Collections[0].Children) != 1 {
		t.Fatalf("集合树不正确：%+v", navigation.Collections)
	}
	if len(navigation.Tags) != 1 || navigation.Tags[0].Name != "重要" {
		t.Fatalf("标签不正确：%+v", navigation.Tags)
	}
	if navigation.Counts.Total != 2 {
		t.Errorf("总数 %d，预期 2", navigation.Counts.Total)
	}
	if navigation.Counts.ByType[domain.TypeFile] != 1 || navigation.Counts.ByType[domain.TypeImage] != 1 {
		t.Errorf("类型计数不正确：%+v", navigation.Counts.ByType)
	}
	// A parent collection does not aggregate its children's members.
	if navigation.Counts.ByCollection[root.ID] != 1 || navigation.Counts.ByCollection[child.ID] != 1 {
		t.Errorf("集合计数不是直接成员：%+v", navigation.Counts.ByCollection)
	}
	if navigation.Counts.ByTag[tag.ID] != 1 {
		t.Errorf("标签计数不正确：%+v", navigation.Counts.ByTag)
	}
}

func TestNavigationEmptyLibraryHasZeroCounts(t *testing.T) {
	ctx := context.Background()
	lib, _ := newLibrary(t)
	navigation, err := lib.Navigation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if navigation.Counts.Total != 0 || len(navigation.Collections) != 0 || len(navigation.Tags) != 0 {
		t.Fatalf("空库导航不正确：%+v", navigation)
	}
}

// TestSearchWithNavigationReadsBothSides guards the combined read a reload
// uses: one call returns the page and the sidebar, and asking for no
// navigation returns none rather than an unrelated snapshot.
func TestSearchWithNavigationReadsBothSides(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	collection, err := lib.CreateCollection(ctx, "", "并入")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: draftFile(t, dir, "合并读取.txt")})
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.SetResourceCollections(ctx, saved.Resource.ID, []string{collection.ID}); err != nil {
		t.Fatal(err)
	}

	page, navigation, err := lib.SearchWithNavigation(ctx, domain.Query{Limit: 10}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Resources) != 1 || page.Resources[0].ID != saved.Resource.ID {
		t.Fatalf("页面不正确：%+v", page.Resources)
	}
	if len(navigation.Collections) != 1 || navigation.Counts.ByCollection[collection.ID] != 1 {
		t.Fatalf("导航不正确：%+v", navigation)
	}

	_, none, err := lib.SearchWithNavigation(ctx, domain.Query{Limit: 10}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(none.Collections) != 0 || len(none.Tags) != 0 || none.Counts.Total != 0 {
		t.Fatalf("未请求导航却返回了快照：%+v", none)
	}
}
