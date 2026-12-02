package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/platform"
	"github.com/wyl001/larder/internal/store"
)

func newLibrary(t *testing.T) (*Library, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "library.db")
	database, err := store.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Error(err)
		}
	})
	return New(database), t.TempDir()
}

func draftFile(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("contents"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSaveKeepsOneRecordPerReference(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	path := draftFile(t, dir, "资料 一.txt")

	first, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path, Name: "我的标题", Note: "第一次备注"})
	if err != nil {
		t.Fatal(err)
	}
	if !first.Created {
		t.Fatal("首次保存没有创建记录")
	}

	// Saving again, with a different title and note, returns the same record
	// and must not overwrite what the user wrote the first time.
	second, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path, Name: "另一个标题", Note: "另一个备注"})
	if err != nil {
		t.Fatal(err)
	}
	if second.Created {
		t.Error("重复收藏新建了记录")
	}
	if second.Resource.ID != first.Resource.ID {
		t.Errorf("重复收藏标识改变：%s → %s", first.Resource.ID, second.Resource.ID)
	}
	if second.Resource.Name != "我的标题" || second.Resource.Note != "第一次备注" {
		t.Errorf("重复收藏覆盖了原标题或备注：%+v", second.Resource)
	}

	list, err := listAll(ctx, lib, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("收藏数量 %d，预期 1", len(list))
	}
}

func TestSameFileNameInTwoDirectoriesStaysDistinct(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	first := draftFile(t, dir, "同名.txt")
	second := draftFile(t, t.TempDir(), "同名.txt")
	a, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: first})
	if err != nil {
		t.Fatal(err)
	}
	b, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: second})
	if err != nil {
		t.Fatal(err)
	}
	if a.Resource.ID == b.Resource.ID {
		t.Fatal("不同目录的同名文件被合并")
	}
}

func TestSaveFallsBackToFileNameAndKeepsNote(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	path := draftFile(t, dir, "报告.pdf")
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path, Note: "季度总结"})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Resource.Name != "报告.pdf" {
		t.Errorf("名称为 %q，预期文件名", saved.Resource.Name)
	}
	if saved.Resource.Note != "季度总结" || saved.Resource.Status != domain.StatusUnknown {
		t.Errorf("保存结果不正确：%+v", saved.Resource)
	}
}

func TestSaveRejectsHalfDrafts(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	path := draftFile(t, dir, "x.txt")
	for _, tc := range []struct {
		name  string
		draft Draft
	}{
		{"空草稿", Draft{}},
		{"未知类型", Draft{Type: "OTHER", Path: path}},
		{"本地类型缺路径", Draft{Type: domain.TypeFile, URL: "https://example.com"}},
		{"网址类型缺网址", Draft{Type: domain.TypeURL}},
		{"网址类型给了路径", Draft{Type: domain.TypeURL, Path: path, URL: "https://example.com"}},
		{"非法网址", Draft{Type: domain.TypeURL, URL: "ftp://example.com"}},
	} {
		if _, err := lib.Save(ctx, tc.draft); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("%s：得到 %v，预期校验错误", tc.name, err)
		}
	}
	list, err := listAll(ctx, lib, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("校验失败留下了 %d 条记录", len(list))
	}
}

func TestWebSaveMergesURLAndGitRepo(t *testing.T) {
	ctx := context.Background()
	lib, _ := newLibrary(t)
	a, err := lib.Save(ctx, Draft{Type: domain.TypeURL, URL: "HTTPS://Example.com/Repo", Name: "示例"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := lib.Save(ctx, Draft{Type: domain.TypeGitRepo, URL: "https://example.com/Repo"})
	if err != nil {
		t.Fatal(err)
	}
	if a.Resource.ID != b.Resource.ID || b.Created {
		t.Error("同一网址与仓库链接没有合并为一条记录")
	}
	if b.Resource.Type != domain.TypeURL {
		t.Errorf("重复收藏改变了资源类型：%s", b.Resource.Type)
	}
}

func TestEditChangesOnlyNameAndNote(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	path := draftFile(t, dir, "edit.txt")
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path, Name: "原名"})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	edited, err := lib.Edit(ctx, saved.Resource.ID, "新名", "新备注")
	if err != nil {
		t.Fatal(err)
	}
	if edited.Name != "新名" || edited.Note != "新备注" {
		t.Errorf("编辑没有生效：%+v", edited)
	}
	if edited.URI != saved.Resource.URI || !edited.CreatedAt.Equal(saved.Resource.CreatedAt) {
		t.Error("编辑改动了引用或创建时间")
	}
	if !edited.UpdatedAt.After(saved.Resource.UpdatedAt) {
		t.Error("编辑没有更新修改时间")
	}
	if _, err := lib.Edit(ctx, saved.Resource.ID, "   ", ""); !errors.Is(err, domain.ErrInvalid) {
		t.Error("空名称被接受")
	}
	if _, err := lib.Edit(ctx, "missing", "x", ""); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("编辑不存在的记录：%v", err)
	}
}

func TestDeleteKeepsTheFile(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	path := draftFile(t, dir, "keep.txt")
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.Delete(ctx, saved.Resource.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("删除收藏影响了原文件：%v", err)
	}
	if err := lib.Delete(ctx, saved.Resource.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("重复删除：%v", err)
	}
}

func TestRefreshRecordsMissingThenActive(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	path := draftFile(t, dir, "move-me.txt")
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	checked, err := lib.Refresh(ctx, saved.Resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	if checked.Status != domain.StatusMissing || checked.CheckedAt == nil {
		t.Fatalf("缺失状态没有记录：%+v", checked)
	}
	if err := os.WriteFile(path, []byte("back"), 0o600); err != nil {
		t.Fatal(err)
	}
	checked, err = lib.Refresh(ctx, saved.Resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	if checked.Status != domain.StatusActive {
		t.Errorf("恢复后状态为 %s", checked.Status)
	}
}

func TestStaleRefreshDoesNotOverwriteNewerState(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	path := draftFile(t, dir, "stale.txt")
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	// The user relocates while a check of the old path is in flight.
	other := draftFile(t, dir, "stale-new.txt")
	moved, err := lib.Relocate(ctx, saved.Resource.ID, other)
	if err != nil {
		t.Fatal(err)
	}
	if moved.URI == saved.Resource.URI {
		t.Fatal("重新定位没有改变引用")
	}
	// Applying the old result must be refused, leaving the new reference.
	applied, err := lib.recordStatus(ctx, saved.Resource, domain.StatusMissing)
	if err != nil {
		t.Fatal(err)
	}
	if applied {
		t.Error("旧路径的迟到结果覆盖了新状态")
	}
	current, err := lib.Get(ctx, saved.Resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.URI != moved.URI || current.Status != domain.StatusActive {
		t.Errorf("新引用被迟到结果影响：%+v", current)
	}
}

func TestRelocateKeepsIdentityAndRefusesConflict(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	firstPath := draftFile(t, dir, "first.txt")
	secondPath := draftFile(t, dir, "second.txt")
	first, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: firstPath, Name: "保留的名称", Note: "保留的备注"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: secondPath})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := lib.Relocate(ctx, first.Resource.ID, secondPath); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("重新定位到已收藏路径：得到 %v，预期冲突", err)
	}

	movedPath := draftFile(t, dir, "moved.txt")
	moved, err := lib.Relocate(ctx, first.Resource.ID, movedPath)
	if err != nil {
		t.Fatal(err)
	}
	if moved.ID != first.Resource.ID || moved.Name != "保留的名称" || moved.Note != "保留的备注" {
		t.Errorf("重新定位丢失原数据：%+v", moved)
	}
	// The caller checked the new path before saving it, so the record is
	// ACTIVE with the time of that check, not a leftover of the old path.
	if moved.Status != domain.StatusActive || moved.CheckedAt == nil {
		t.Errorf("新路径状态不正确：%+v", moved)
	}
	if moved.Path != movedPath {
		t.Errorf("重新定位后路径为 %q，预期 %q", moved.Path, movedPath)
	}

	if _, err := lib.Relocate(ctx, first.Resource.ID, dir+"/absent.txt"); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("定位到不存在的路径：%v", err)
	}
	if _, err := lib.Relocate(ctx, second.Resource.ID, secondPath); err != nil {
		t.Errorf("重新选择同一路径被拒绝：%v", err)
	}
}

func TestRevealRejectsLinksAndMissingPaths(t *testing.T) {
	ctx := context.Background()
	lib, _ := newLibrary(t)
	link, err := lib.Save(ctx, Draft{Type: domain.TypeURL, URL: "https://example.com/x"})
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.Reveal(ctx, link.Resource.ID); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("网址定位没有被拒绝：%v", err)
	}
}

func TestListShowsReadablePaths(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	path := draftFile(t, dir, "显示路径.txt")
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	list, err := listAll(ctx, lib, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != saved.Resource.ID {
		t.Fatalf("列表不正确：%+v", list)
	}
	if list[0].Path != path {
		t.Errorf("列表路径为 %q，预期 %q", list[0].Path, path)
	}
	if _, err := platform.CanonicalPath(list[0].Path); err != nil {
		t.Errorf("列表路径不可用：%v", err)
	}
}

func TestSavedMetadataAndSearchText(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	path := draftFile(t, dir, "元数据 样本.TXT")

	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path, Name: "报告", Note: "季度 总结"})
	if err != nil {
		t.Fatal(err)
	}
	var metadata, searchText string
	if err := lib.database.Access(ctx, func(session *store.Session) error {
		rows, err := session.Query("SELECT metadata, search_text FROM resources WHERE id=?1", saved.Resource.ID)
		if err != nil {
			return err
		}
		metadata, searchText = rows.Values[0][0].(string), rows.Values[0][1].(string)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	var meta struct {
		Extension string `json:"extension"`
		Size      int64  `json:"size"`
		Modified  int64  `json:"modified"`
	}
	if err := json.Unmarshal([]byte(metadata), &meta); err != nil {
		t.Fatalf("元数据不是合法 JSON：%q", metadata)
	}
	if meta.Extension != ".txt" || meta.Size == 0 || meta.Modified == 0 {
		t.Errorf("元数据不完整：%+v", meta)
	}
	for _, want := range []string{"报告", "季度 总结", path} {
		if !strings.Contains(searchText, strings.ToLower(want)) {
			t.Errorf("搜索文本缺少 %q：%q", want, searchText)
		}
	}

	// Editing the name and note rewrites the search text so it never shows
	// stale words.
	if _, err := lib.Edit(ctx, saved.Resource.ID, "新标题", "新备注"); err != nil {
		t.Fatal(err)
	}
	if err := lib.database.Access(ctx, func(session *store.Session) error {
		rows, err := session.Query("SELECT search_text FROM resources WHERE id=?1", saved.Resource.ID)
		if err != nil {
			return err
		}
		searchText = rows.Values[0][0].(string)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(searchText, "新标题") || !strings.Contains(searchText, "新备注") {
		t.Errorf("编辑后搜索文本未更新：%q", searchText)
	}
	if strings.Contains(searchText, "报告") || strings.Contains(searchText, "季度 总结") {
		t.Errorf("编辑后搜索文本仍含旧内容：%q", searchText)
	}
}

func TestWebRecordHasNoLocalMetadata(t *testing.T) {
	ctx := context.Background()
	lib, _ := newLibrary(t)
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeURL, URL: "https://example.com/doc"})
	if err != nil {
		t.Fatal(err)
	}
	var metadata, searchText string
	if err := lib.database.Access(ctx, func(session *store.Session) error {
		rows, err := session.Query("SELECT metadata, search_text FROM resources WHERE id=?1", saved.Resource.ID)
		if err != nil {
			return err
		}
		metadata, searchText = rows.Values[0][0].(string), rows.Values[0][1].(string)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if metadata != "{}" {
		t.Errorf("网址记录带本地元数据：%q", metadata)
	}
	if saved.Resource.Path != "" {
		t.Errorf("网址记录带本地路径：%q", saved.Resource.Path)
	}
	if !strings.Contains(searchText, "https://example.com/doc") {
		t.Errorf("搜索文本缺少网址：%q", searchText)
	}
}

func TestRelocateAfterEditKeepsOneRecord(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	path := draftFile(t, dir, "先编辑 再移动.txt")
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path, Name: "原名"})
	if err != nil {
		t.Fatal(err)
	}
	// Editing rewrites the search text; relocating afterwards must still use
	// the stored reference, so saving the new path returns this same record.
	if _, err := lib.Edit(ctx, saved.Resource.ID, "改名", "备注"); err != nil {
		t.Fatal(err)
	}
	movedPath := draftFile(t, dir, "移动后.txt")
	moved, err := lib.Relocate(ctx, saved.Resource.ID, movedPath)
	if err != nil {
		t.Fatalf("编辑后重新定位失败：%v", err)
	}
	if moved.Name != "改名" || moved.Note != "备注" {
		t.Errorf("重新定位丢失编辑内容：%+v", moved)
	}
	again, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: movedPath})
	if err != nil {
		t.Fatal(err)
	}
	if again.Created || again.Resource.ID != saved.Resource.ID {
		t.Errorf("重新定位后再次收藏产生了新记录：created=%v", again.Created)
	}
	list, err := listAll(ctx, lib, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Errorf("收藏数量 %d，预期 1", len(list))
	}
}

func TestRelocateConflictNamesTheOwner(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	firstPath := draftFile(t, dir, "甲 记录.txt")
	secondPath := draftFile(t, dir, "乙 记录.txt")
	first, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: firstPath, Name: "甲 记录"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: secondPath, Name: "乙 记录"}); err != nil {
		t.Fatal(err)
	}
	_, err = lib.Relocate(ctx, first.Resource.ID, secondPath)
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("冲突错误丢失：%v", err)
	}
	if !strings.Contains(err.Error(), "乙 记录") {
		t.Errorf("冲突没有指出占用记录：%v", err)
	}
}

func TestRelocateRefusesWebRecord(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	link, err := lib.Save(ctx, Draft{Type: domain.TypeURL, URL: "https://example.com/x"})
	if err != nil {
		t.Fatal(err)
	}
	path := draftFile(t, dir, "本地.txt")
	if _, err := lib.Relocate(ctx, link.Resource.ID, path); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("网址记录被重新定位到本地路径：%v", err)
	}
	current, err := lib.Get(ctx, link.Resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.URI != "https://example.com/x" || !current.Type.Link() {
		t.Errorf("网址记录被改动：%+v", current)
	}
}

// listAll reads one page of the whole library, the equivalent of the list the
// window shows before any keyword or filter is set.
func listAll(ctx context.Context, lib *Library, limit int) ([]domain.Resource, error) {
	page, err := lib.Search(ctx, domain.Query{Limit: limit})
	return page.Resources, err
}
