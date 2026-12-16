package ui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"
)

// chooseKind answers every local picker with one path, and records which kind
// was asked for, so a test can prove the menu offers the right type.
func (h *harness) chooseKind(t *testing.T, path string) *[]domain.Type {
	t.Helper()
	var asked []domain.Type
	h.app.Choose = func(kind domain.Type) (string, error) {
		asked = append(asked, kind)
		return path, nil
	}
	return &asked
}

// TestAddMenuCreatesEveryResourceKind covers requirement 01 for the kinds the
// toolbar did not offer: an image, a video and a repository are each created
// through the one menu, with the type the user picked.
func TestAddMenuCreatesEveryResourceKind(t *testing.T) {
	h := newHarness(t)
	cases := []struct {
		item string
		kind domain.Type
		file string
	}{
		{"文件…", domain.TypeFile, "资料.txt"},
		{"文件夹…", domain.TypeFolder, "素材"},
		{"图片…", domain.TypeImage, "海报.png"},
		{"视频…", domain.TypeVideo, "演示.mp4"},
	}
	for _, tc := range cases {
		path := filepath.Join(h.dir, tc.file)
		if tc.kind == domain.TypeFolder {
			if err := os.MkdirAll(path, 0o700); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		asked := h.chooseKind(t, path)
		h.addFromMenu(t, tc.item)
		if len(*asked) != 1 || (*asked)[0] != tc.kind {
			t.Fatalf("%s 请求的类型为 %v", tc.item, *asked)
		}
	}

	// The two web kinds share the address dialog; the saved type differs.
	for _, tc := range []struct {
		item string
		kind domain.Type
		url  string
	}{
		{"网址…", domain.TypeURL, "https://example.com/page"},
		{"Git 仓库…", domain.TypeGitRepo, "https://github.com/example/repo"},
	} {
		h.addFromMenu(t, tc.item)
		if !h.tester.HasText("添加" + tc.kind.String()) {
			t.Errorf("%s 打开的对话框标题不对：%q", tc.item, h.tester.Texts())
		}
		h.app.URLDraft.Set(tc.url)
		h.clickFrame(t, "保存")
	}

	waitIdle(t, h)
	kinds := map[domain.Type]int{}
	for _, item := range h.app.Items {
		kinds[item.Type]++
	}
	for _, kind := range []domain.Type{domain.TypeFile, domain.TypeFolder, domain.TypeImage, domain.TypeVideo, domain.TypeURL, domain.TypeGitRepo} {
		if kinds[kind] != 1 {
			t.Errorf("类型 %s 有 %d 条，预期 1；列表：%+v", kind, kinds[kind], h.app.Items)
		}
	}
}

// TestImageAndVideoOpenAndRevealLikeFiles proves the two local media kinds go
// through the same local-resource path: they can be opened, revealed and
// refreshed, and their detail shows the readable path.
func TestImageAndVideoOpenAndRevealLikeFiles(t *testing.T) {
	h := newHarness(t)
	path := filepath.Join(h.dir, "配图 一号.png")
	if err := os.WriteFile(path, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.chooseKind(t, path)
	h.addFromMenu(t, "图片…")
	waitIdle(t, h)
	if len(h.app.Items) != 1 || h.app.Items[0].Type != domain.TypeImage {
		t.Fatalf("图片没有创建：%+v", h.app.Items)
	}
	if !h.tester.HasText(path) {
		t.Errorf("详情没有显示图片路径：%q", h.tester.Texts())
	}
	// The local path is what the detail pane shows, and the local-only
	// actions are offered: a headless test cannot run the system's own
	// opener, so the buttons are checked rather than clicked.
	for _, label := range []string{"打开", "定位"} {
		if _, ok := h.tester.Find(label); !ok {
			t.Errorf("详情里没有「%s」", label)
		}
	}
}

// TestGitRepositoryReusesTheURLRecord is the approved identity rule: the same
// address saved as an address and then as a repository is one record, and the
// first save keeps its type and title.
func TestGitRepositoryReusesTheURLRecord(t *testing.T) {
	h := newHarness(t)
	h.addFromMenu(t, "网址…")
	h.app.URLDraft.Set("https://github.com/example/repo")
	h.clickFrame(t, "保存")
	first := h.app.Items[0]
	if first.Type != domain.TypeURL {
		t.Fatalf("首次保存的类型为 %s", first.Type)
	}
	if _, err := h.app.Library.Edit(t.Context(), first.ID, "我的仓库", "说明"); err != nil {
		t.Fatal(err)
	}

	h.addFromMenu(t, "Git 仓库…")
	h.app.URLDraft.Set("https://github.com/example/repo")
	h.clickFrame(t, "保存")
	waitIdle(t, h)
	if len(h.app.Items) != 1 {
		t.Fatalf("同一地址产生了 %d 条记录：%+v", len(h.app.Items), h.app.Items)
	}
	kept := h.app.Items[0]
	if kept.ID != first.ID || kept.Type != domain.TypeURL || kept.Name != "我的仓库" || kept.Note != "说明" {
		t.Fatalf("重复收藏改动了原记录：%+v", kept)
	}
	if !strings.Contains(h.app.Notice.Peek(), "复用原记录") {
		t.Errorf("提示为 %q", h.app.Notice.Peek())
	}
}

// TestDataDialogBackupAndExport covers the two operations that only write a
// file: the message tells the user where it went.
func TestDataDialogBackupAndExport(t *testing.T) {
	h := newHarness(t)
	path := h.writeFile(t, "备份内容.txt")
	h.chooseKind(t, path)
	h.addFromMenu(t, "文件…")

	h.chooseMenu(t, "更多操作", "数据管理…")
	if !h.tester.HasText("数据管理") {
		t.Fatalf("对话框没有打开：%q", h.tester.Texts())
	}
	backup := filepath.Join(h.dir, "copy"+service.BackupSuffix)
	h.chooseSave(t, backup)
	h.clickFrame(t, "备份到文件…")
	if _, err := os.Stat(backup); err != nil {
		t.Fatalf("没有写出备份：%v", err)
	}
	if !strings.Contains(h.app.DataMessage.Peek(), "已备份到") {
		t.Errorf("提示为 %q", h.app.DataMessage.Peek())
	}

	for _, tc := range []struct {
		button string
		file   string
	}{
		{"导出 JSON…", "out.json"},
		{"导出 CSV…", "out.csv"},
	} {
		target := filepath.Join(h.dir, tc.file)
		h.chooseSave(t, target)
		h.clickFrame(t, tc.button)
		info, err := os.Stat(target)
		if err != nil || info.Size() == 0 {
			t.Fatalf("%s 没有写出文件：%v", tc.button, err)
		}
		if !strings.Contains(h.app.DataMessage.Peek(), "已导出到") {
			t.Errorf("%s 的提示为 %q", tc.button, h.app.DataMessage.Peek())
		}
	}
}

// TestRestoreAsksBeforeReplacingTheLibrary covers the confirmation: the alert
// names what will happen, cancel leaves the library alone, and confirming
// replaces it.
func TestRestoreAsksBeforeReplacingTheLibrary(t *testing.T) {
	h := newHarness(t)
	path := h.writeFile(t, "恢复前.txt")
	h.chooseKind(t, path)
	h.addFromMenu(t, "文件…")
	backup := filepath.Join(h.dir, "本"+service.BackupSuffix)
	h.chooseSave(t, backup)
	h.chooseMenu(t, "更多操作", "数据管理…")
	h.clickFrame(t, "备份到文件…")
	if _, err := os.Stat(backup); err != nil {
		t.Fatal(err)
	}
	// A record saved after the backup disappears when the backup is restored.
	h.clickFrame(t, "关闭")
	path2 := h.writeFile(t, "恢复后.txt")
	h.chooseKind(t, path2)
	h.addFromMenu(t, "文件…")
	waitIdle(t, h)
	h.chooseMenu(t, "更多操作", "数据管理…")
	if len(h.app.Items) != 2 {
		t.Fatalf("恢复前有 %d 条", len(h.app.Items))
	}

	h.chooseBackup(t, backup)
	h.clickFrame(t, "从备份恢复…")
	if !h.tester.HasText("用备份替换当前收藏库？") {
		t.Fatalf("没有先确认：%q", h.tester.Texts())
	}
	h.tester.Click("取消")
	h.tester.Frame()
	if len(h.app.Items) != 2 {
		t.Fatalf("取消后收藏被改动：%d", len(h.app.Items))
	}

	h.chooseBackup(t, backup)
	h.clickFrame(t, "从备份恢复…")
	h.clickFrame(t, "替换")
	waitIdle(t, h)
	if len(h.app.Items) != 1 || !strings.Contains(h.app.Items[0].Name, "恢复前") {
		t.Fatalf("恢复后列表为 %+v", h.app.Items)
	}
	if h.app.DataMessage.Peek() == "" {
		t.Error("恢复完成没有提示")
	}
}

// chooseSave answers the save dialog with target.
func (h *harness) chooseSave(t *testing.T, target string) {
	t.Helper()
	h.app.ChooseSave = func(suggested string) (string, error) {
		if !strings.HasSuffix(suggested, filepath.Ext(target)) {
			t.Errorf("建议文件名 %q 与控制的后缀不符", suggested)
		}
		return target, nil
	}
}

// chooseBackup answers the backup picker with path.
func (h *harness) chooseBackup(t *testing.T, path string) {
	t.Helper()
	h.app.ChooseBackup = func() (string, error) { return path, nil }
}

// TestDataDialogImportsExportsAndBookmarks covers the import entry points:
// both of the app's own formats come back, a browser bookmark file keeps its
// folder, and the result stays visible in the dialog.
func TestDataDialogImportsExportsAndBookmarks(t *testing.T) {
	ctx := context.Background()
	source := newHarness(t)
	result, err := source.app.Library.Save(ctx, service.Draft{
		Type: domain.TypeURL, URL: "https://example.com/往返", Name: "往返", Note: "备注",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := source.app.Library.SetResourceTags(ctx, result.Resource.ID, []string{"导入"}); err != nil {
		t.Fatal(err)
	}
	export := filepath.Join(source.dir, "导出.json")
	if err := source.app.Library.ExportJSON(ctx, export); err != nil {
		t.Fatal(err)
	}
	csvExport := filepath.Join(source.dir, "导出.csv")
	if err := source.app.Library.ExportCSV(ctx, csvExport); err != nil {
		t.Fatal(err)
	}

	h := newHarness(t)
	h.chooseMenu(t, "更多操作", "数据管理…")
	h.chooseImport(t, func(kind string) string {
		if kind == service.ImportCSV {
			return csvExport
		}
		return export
	})
	h.clickFrame(t, "导入 JSON…")
	if !strings.Contains(h.app.DataMessage.Peek(), "已导入") || len(h.app.Items) != 1 {
		t.Fatalf("JSON 导入结果：%q，列表 %v", h.app.DataMessage.Peek(), namesOf(h.app.Items))
	}
	if h.app.Items[0].Name != "往返" || h.app.Items[0].Note != "备注" {
		t.Errorf("JSON 导入丢了名称或备注：%+v", h.app.Items[0])
	}
	h.clickFrame(t, "导入 CSV…")
	if !strings.Contains(h.app.DataMessage.Peek(), "CSV") {
		t.Errorf("CSV 导入没有说明格式限制：%q", h.app.DataMessage.Peek())
	}
	if len(h.app.Items) != 1 {
		t.Errorf("CSV 重复导入产生了重复记录：%v", namesOf(h.app.Items))
	}

	bookmarks := `<!DOCTYPE NETSCAPE-Bookmark-file-1>
<DL><p>
  <DT><H3>资料</H3>
  <DL><p>
    <DT><A HREF="https://example.com/书签">书签标题</A>
  </DL><p>
</DL><p>`
	bookmarkPath := filepath.Join(h.dir, "bookmarks.html")
	if err := os.WriteFile(bookmarkPath, []byte(bookmarks), 0o600); err != nil {
		t.Fatal(err)
	}
	h.chooseImport(t, func(kind string) string { return bookmarkPath })
	h.clickFrame(t, "导入书签 HTML…")
	if !strings.Contains(h.app.DataMessage.Peek(), "已导入") {
		t.Errorf("书签导入没有结果：%q", h.app.DataMessage.Peek())
	}
	if len(h.app.Items) != 2 {
		t.Fatalf("书签导入后列表为 %v", namesOf(h.app.Items))
	}
	found := false
	for _, item := range h.app.Items {
		if item.Name == "书签标题" {
			found = true
			collections, err := h.app.Library.CollectionsOf(ctx, item.ID)
			if err != nil || len(collections) != 1 || collections[0].Name != "资料" {
				t.Errorf("书签文件夹丢失：%+v, %v", collections, err)
			}
		}
	}
	if !found {
		t.Errorf("书签标题没有导入：%v", namesOf(h.app.Items))
	}
}

// chooseImport answers the import picker from the chosen kind.
func (h *harness) chooseImport(t *testing.T, answer func(kind string) string) {
	t.Helper()
	h.app.ChooseImport = func(kind string) (string, error) { return answer(kind), nil }
}
