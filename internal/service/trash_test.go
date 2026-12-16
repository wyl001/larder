package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/wyl001/larder/internal/domain"
)

func TestDeleteMovesToTrashAndNeverTouchesTheFile(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	path := filepath.Join(dir, "原始文件.txt")
	if err := os.WriteFile(path, []byte("保留"), 0o600); err != nil {
		t.Fatal(err)
	}
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path, Name: "重要资料", Note: "别删文件"})
	if err != nil {
		t.Fatal(err)
	}
	collection, err := lib.CreateCollection(ctx, "", "工作")
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.SetResourceCollections(ctx, saved.Resource.ID, []string{collection.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.SetResourceTags(ctx, saved.Resource.ID, []string{"重要"}); err != nil {
		t.Fatal(err)
	}

	if err := lib.Delete(ctx, saved.Resource.ID); err != nil {
		t.Fatal(err)
	}
	// The original file is untouched.
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("删除收藏改动了原始文件：%v", err)
	}
	// It left the ordinary list and entered the recycle bin.
	active, err := lib.Search(ctx, domain.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if len(active.Resources) != 0 {
		t.Fatalf("删除后普通列表仍有记录：%+v", active.Resources)
	}
	trash, err := lib.Search(ctx, domain.Query{Scope: domain.ScopeTrash})
	if err != nil {
		t.Fatal(err)
	}
	if len(trash.Resources) != 1 || trash.Resources[0].ID != saved.Resource.ID {
		t.Fatalf("回收站列表不正确：%+v", trash.Resources)
	}
	if trash.Resources[0].DeletedAt == nil {
		t.Fatalf("回收站记录没有删除时间：%+v", trash.Resources[0])
	}

	// Restoring keeps the note, collections and tags.
	if err := lib.RestoreDeleted(ctx, saved.Resource.ID); err != nil {
		t.Fatal(err)
	}
	resource, collections, tags, err := lib.Details(ctx, saved.Resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	if resource.DeletedAt != nil || resource.Name != "重要资料" || resource.Note != "别删文件" {
		t.Fatalf("恢复后记录不正确：%+v", resource)
	}
	if len(collections) != 1 || collections[0].Name != "工作" || len(tags) != 1 || tags[0].Name != "重要" {
		t.Fatalf("恢复后关联不正确：%+v / %+v", collections, tags)
	}
}

func TestSavingAReferenceInTrashBringsItBack(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	path := filepath.Join(dir, "重复.txt")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path, Name: "原名称", Note: "原备注"})
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.Delete(ctx, saved.Resource.ID); err != nil {
		t.Fatal(err)
	}
	again, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path, Name: "新名称", Note: "新备注"})
	if err != nil {
		t.Fatal(err)
	}
	if again.Created {
		t.Errorf("保存回收站中的引用创建了新记录")
	}
	if again.Resource.ID != saved.Resource.ID {
		t.Errorf("恢复的记录不是原来那条：%q 预期 %q", again.Resource.ID, saved.Resource.ID)
	}
	if again.Resource.Name != "原名称" || again.Resource.Note != "原备注" {
		t.Errorf("恢复覆盖了原记录的名称或备注：%+v", again.Resource)
	}
	if again.Resource.DeletedAt != nil {
		t.Errorf("保存引用后记录仍在回收站：%+v", again.Resource.DeletedAt)
	}
}

func TestPurgeAndEmptyTrashRemoveRecordsOnly(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	var paths []string
	var ids []string
	for _, name := range []string{"一.txt", "二.txt"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path, Name: name})
		if err != nil {
			t.Fatal(err)
		}
		if err := lib.Delete(ctx, saved.Resource.ID); err != nil {
			t.Fatal(err)
		}
		paths, ids = append(paths, path), append(ids, saved.Resource.ID)
	}
	// A record that is not in the bin cannot be purged.
	keep, err := lib.Save(ctx, Draft{Type: domain.TypeURL, URL: "https://example.com/keep"})
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.Purge(ctx, keep.Resource.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("永久删除未入回收站的记录得到 %v", err)
	}

	if err := lib.Purge(ctx, ids[0]); err != nil {
		t.Fatal(err)
	}
	removed, err := lib.EmptyTrash(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Errorf("清空回收站删除 %d 条，预期 1", removed)
	}
	for _, path := range paths {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("永久删除改动了原始文件 %s：%v", path, err)
		}
	}
	if _, err := lib.Get(ctx, ids[0]); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("永久删除后仍能读到记录：%v", err)
	}
	if _, err := lib.Get(ctx, keep.Resource.ID); err != nil {
		t.Errorf("清空回收站删掉了普通记录：%v", err)
	}
}
