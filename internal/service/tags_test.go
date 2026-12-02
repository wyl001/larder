package service

import (
	"context"
	"errors"
	"testing"

	"github.com/wyl001/larder/internal/domain"
)

func TestCreateTagReusesExistingName(t *testing.T) {
	ctx := context.Background()
	lib, _ := newLibrary(t)
	first, created, err := lib.CreateTag(ctx, "重要")
	if err != nil {
		t.Fatal(err)
	}
	if !created || first.Name != "重要" {
		t.Fatalf("首次创建：created=%v tag=%+v", created, first)
	}
	second, created, err := lib.CreateTag(ctx, " 重要 ")
	if err != nil {
		t.Fatal(err)
	}
	if created || second.ID != first.ID {
		t.Errorf("同名标签没有复用：created=%v id=%q vs %q", created, second.ID, first.ID)
	}
	if _, _, err := lib.CreateTag(ctx, "   "); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("空标签名被接受：%v", err)
	}
	tags, err := lib.Tags(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 1 {
		t.Errorf("标签数量 %d，预期 1", len(tags))
	}
}

func TestRenameTagRejectsDuplicateName(t *testing.T) {
	ctx := context.Background()
	lib, _ := newLibrary(t)
	first, _, err := lib.CreateTag(ctx, "甲")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := lib.CreateTag(ctx, "乙"); err != nil {
		t.Fatal(err)
	}
	if err := lib.RenameTag(ctx, first.ID, "乙"); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("重命名为已存在名称：%v", err)
	}
	if err := lib.RenameTag(ctx, first.ID, "丙"); err != nil {
		t.Errorf("合法重命名被拒绝：%v", err)
	}
	if err := lib.RenameTag(ctx, "missing", "丁"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("重命名不存在标签：%v", err)
	}
}

func TestSetResourceTagsCreatesAndReplaces(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: draftFile(t, dir, "带标签.txt")})
	if err != nil {
		t.Fatal(err)
	}
	tags, err := lib.SetResourceTags(ctx, saved.Resource.ID, []string{"重要", " 资料 ", "重要", ""})
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 2 {
		t.Fatalf("标签数量 %d，预期 2：%+v", len(tags), tags)
	}
	// Replacing removes the ones left out without touching the resource.
	tags, err = lib.SetResourceTags(ctx, saved.Resource.ID, []string{"资料", "待读"})
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 2 {
		t.Fatalf("替换后标签数量 %d：%+v", len(tags), tags)
	}
	names := map[string]bool{}
	for _, tag := range tags {
		names[tag.Name] = true
	}
	if names["重要"] {
		t.Error("被移除的标签仍然关联")
	}
	if !names["资料"] || !names["待读"] {
		t.Errorf("标签关联不正确：%+v", tags)
	}
	again, err := lib.Get(ctx, saved.Resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Name != saved.Resource.Name {
		t.Errorf("改标签影响了收藏：%+v", again)
	}
	if _, err := lib.SetResourceTags(ctx, "missing", []string{"x"}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("为不存在的收藏设置标签：%v", err)
	}
}

func TestDeleteTagKeepsResources(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: draftFile(t, dir, "保留.txt")})
	if err != nil {
		t.Fatal(err)
	}
	tags, err := lib.SetResourceTags(ctx, saved.Resource.ID, []string{"要删除", "要保留"})
	if err != nil {
		t.Fatal(err)
	}
	var target domain.Tag
	for _, tag := range tags {
		if tag.Name == "要删除" {
			target = tag
		}
	}
	if err := lib.DeleteTag(ctx, target.ID); err != nil {
		t.Fatal(err)
	}
	remaining, err := lib.TagsOf(ctx, saved.Resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 1 || remaining[0].Name != "要保留" {
		t.Errorf("删除标签后的关联不正确：%+v", remaining)
	}
	if _, err := lib.Get(ctx, saved.Resource.ID); err != nil {
		t.Fatalf("删除标签删除了收藏：%v", err)
	}
	if err := lib.DeleteTag(ctx, target.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("重复删除标签：%v", err)
	}
}

func TestTagScopeListsTaggedResources(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	tagged, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: draftFile(t, dir, "有标签.txt")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: draftFile(t, dir, "无标签.txt")}); err != nil {
		t.Fatal(err)
	}
	tags, err := lib.SetResourceTags(ctx, tagged.Resource.ID, []string{"关注"})
	if err != nil {
		t.Fatal(err)
	}
	list, err := searchAll(ctx, lib, domain.Query{TagID: tags[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != tagged.Resource.ID {
		t.Errorf("标签范围不正确：%+v", list)
	}
}

func TestDetailsReturnsCollectionsAndTags(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	path := draftFile(t, dir, "详情 目标.txt")
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path, Name: "详情", Note: "备注内容"})
	if err != nil {
		t.Fatal(err)
	}
	collection, err := lib.CreateCollection(ctx, "", "分组")
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.SetResourceCollections(ctx, saved.Resource.ID, []string{collection.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.SetResourceTags(ctx, saved.Resource.ID, []string{"标签甲"}); err != nil {
		t.Fatal(err)
	}

	resource, collections, tags, err := lib.Details(ctx, saved.Resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	if resource.Name != "详情" || resource.Note != "备注内容" || resource.Path != path {
		t.Errorf("详情字段不正确：%+v", resource)
	}
	if len(collections) != 1 || collections[0].Name != "分组" {
		t.Errorf("详情集合不正确：%+v", collections)
	}
	if len(tags) != 1 || tags[0].Name != "标签甲" {
		t.Errorf("详情标签不正确：%+v", tags)
	}
	if _, _, _, err := lib.Details(ctx, "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("不存在的收藏详情：%v", err)
	}
}
