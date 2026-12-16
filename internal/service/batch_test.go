package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wyl001/larder/internal/domain"
)

func TestBatchAddsTagsAndCollectionsWithoutRemovingExisting(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	collection, err := lib.CreateCollection(ctx, "", "工作")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, name := range []string{"甲.txt", "乙.txt", "丙.txt"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path, Name: name})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, saved.Resource.ID)
	}
	if _, err := lib.SetResourceTags(ctx, ids[0], []string{"原有"}); err != nil {
		t.Fatal(err)
	}
	if err := lib.SetResourceCollections(ctx, ids[0], []string{collection.ID}); err != nil {
		t.Fatal(err)
	}

	result := lib.AddTagsToMany(ctx, ids, []string{"批量", "原有", "批量"})
	if result.Succeeded != 3 || len(result.Failed) != 0 {
		t.Fatalf("批量标签结果：%+v", result)
	}
	for _, id := range ids {
		tags, err := lib.TagsOf(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		names := map[string]bool{}
		for _, tag := range tags {
			names[tag.Name] = true
		}
		if !names["批量"] || !names["原有"] {
			t.Errorf("记录 %s 的标签为 %v，预期包含批量与原有", id, names)
		}
	}

	result = lib.AddCollectionsToMany(ctx, ids, []string{collection.ID})
	if result.Succeeded != 3 || len(result.Failed) != 0 {
		t.Fatalf("批量集合结果：%+v", result)
	}
	for _, id := range ids {
		members, err := lib.CollectionsOf(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if len(members) != 1 || members[0].ID != collection.ID {
			t.Errorf("记录 %s 的集合为 %+v", id, members)
		}
	}
	if message := result.Summary("批量分配集合"); !strings.Contains(message, "成功") && !strings.Contains(message, "完成") {
		t.Errorf("批量结果提示为 %q", message)
	}
}

func TestBatchDeleteMovesToTrashAndBatchRefreshReportsEachRecord(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	var ids []string
	for _, name := range []string{"保留.txt", "删除一.txt", "删除二.txt"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path, Name: name})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, saved.Resource.ID)
	}

	result := lib.DeleteMany(ctx, ids[1:])
	if result.Succeeded != 2 || len(result.Failed) != 0 {
		t.Fatalf("批量删除结果：%+v", result)
	}
	for _, name := range []string{"删除一.txt", "删除二.txt"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("批量删除改动了原始文件 %s：%v", name, err)
		}
	}
	active, err := lib.Search(ctx, domain.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if len(active.Resources) != 1 {
		t.Errorf("批量删除后普通列表为 %+v", active.Resources)
	}
	trash, err := lib.Search(ctx, domain.Query{Scope: domain.ScopeTrash})
	if err != nil {
		t.Fatal(err)
	}
	if len(trash.Resources) != 2 {
		t.Errorf("批量删除后回收站为 %+v", trash.Resources)
	}

	// A missing path is a successful check with a MISSING status; a record
	// that no longer exists is reported as a failure for that record.
	missingPath := filepath.Join(dir, "会消失.txt")
	if err := os.WriteFile(missingPath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: missingPath, Name: "会消失.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(missingPath); err != nil {
		t.Fatal(err)
	}
	refresh := lib.RefreshMany(ctx, []string{saved.Resource.ID, "does-not-exist"})
	if refresh.Succeeded != 1 || len(refresh.Failed) != 1 {
		t.Fatalf("批量刷新结果：%+v", refresh)
	}
	if !strings.Contains(refresh.Summary("批量刷新状态"), "失败 1 条") {
		t.Errorf("批量刷新提示没有说明失败：%q", refresh.Summary("批量刷新状态"))
	}
	stored, err := lib.Get(ctx, saved.Resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != domain.StatusMissing {
		t.Errorf("失效文件的状态为 %s，预期缺失", stored.Status)
	}
}
