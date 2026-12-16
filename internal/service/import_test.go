package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/store"
)

// seedImportLibrary builds a small library with a collection tree, a tag and
// two resources, one of them opened and checked.
func seedImportLibrary(t *testing.T) (*Library, string, map[string]string) {
	t.Helper()
	lib, dir := newLibrary(t)
	ctx := context.Background()
	parent, err := lib.CreateCollection(ctx, "", "工作")
	if err != nil {
		t.Fatal(err)
	}
	child, err := lib.CreateCollection(ctx, parent.ID, "项目")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "资料.txt")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path, Name: "资料", Note: "文件备注"})
	if err != nil {
		t.Fatal(err)
	}
	url, err := lib.Save(ctx, Draft{Type: domain.TypeURL, URL: "https://example.com/资料?q=1", Name: "网址", Note: "网址备注"})
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.SetResourceCollections(ctx, file.Resource.ID, []string{parent.ID, child.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.SetResourceTags(ctx, file.Resource.ID, []string{"重要", "工作"}); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.SetResourceTags(ctx, url.Resource.ID, []string{"工作"}); err != nil {
		t.Fatal(err)
	}
	opened := time.UnixMilli(1_700_000_100_000).UTC()
	if err := lib.database.Access(ctx, func(session *store.Session) error {
		return session.MarkOpened(file.Resource.ID, opened)
	}); err != nil {
		t.Fatal(err)
	}
	return lib, dir, map[string]string{"parent": parent.ID, "child": child.ID, "file": file.Resource.ID, "url": url.Resource.ID}
}

func TestJSONExportImportsBackWithoutLosingFields(t *testing.T) {
	ctx := context.Background()
	source, _, _ := seedImportLibrary(t)
	target := filepath.Join(t.TempDir(), "导出.json")
	if err := source.ExportJSON(ctx, target); err != nil {
		t.Fatal(err)
	}

	dest, _ := newLibrary(t)
	result, err := dest.ImportJSON(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	if result.ResourcesCreated != 2 || result.ResourcesReused != 0 {
		t.Errorf("导入计数不正确：%+v", result)
	}
	if result.CollectionsCreated != 2 {
		t.Errorf("集合没有完整导入：%+v", result)
	}
	if result.TagsCreated != 2 {
		t.Errorf("标签没有完整导入：%+v", result)
	}
	page, err := dest.Search(ctx, domain.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Resources) != 2 {
		t.Fatalf("导入后资源数 %d，预期 2", len(page.Resources))
	}
	byName := map[string]domain.Resource{}
	for _, resource := range page.Resources {
		byName[resource.Name] = resource
	}
	file, ok := byName["资料"]
	if !ok {
		t.Fatalf("文件资源没有导入：%+v", byName)
	}
	if file.Note != "文件备注" || file.OpenedAt == nil || file.OpenedAt.UnixMilli() != 1_700_000_100_000 {
		t.Errorf("文件字段没有完整往返：%+v", file)
	}
	url, ok := byName["网址"]
	if !ok || url.Note != "网址备注" || url.URI != "https://example.com/%E8%B5%84%E6%96%99?q=1" {
		t.Errorf("网址字段没有完整往返：%+v", url)
	}
	collections, err := dest.CollectionsOf(ctx, file.ID)
	if err != nil {
		t.Fatal(err)
	}
	tags, err := dest.TagsOf(ctx, file.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(collections) != 2 {
		t.Errorf("集合归属没有导入：%+v", collections)
	}
	if len(tags) != 2 {
		t.Errorf("标签归属没有导入：%+v", tags)
	}
	// Re-importing the same document reuses every record and does not
	// overwrite what the user changed here.
	if _, err := dest.Edit(ctx, file.ID, "改过的名称", "改过的备注"); err != nil {
		t.Fatal(err)
	}
	again, err := dest.ImportJSON(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	if again.ResourcesCreated != 0 || again.ResourcesReused != 2 {
		t.Errorf("重复导入计数不正确：%+v", again)
	}
	stored, err := dest.Get(ctx, file.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Name != "改过的名称" || stored.Note != "改过的备注" {
		t.Errorf("重复导入覆盖了名称或备注：%+v", stored)
	}
}

func TestCSVExportImportsResourcesAndReportsWhatItCannotCarry(t *testing.T) {
	ctx := context.Background()
	source, _, _ := seedImportLibrary(t)
	target := filepath.Join(t.TempDir(), "导出.csv")
	if err := source.ExportCSV(ctx, target); err != nil {
		t.Fatal(err)
	}

	dest, _ := newLibrary(t)
	result, err := dest.ImportCSV(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	if result.ResourcesCreated != 2 {
		t.Errorf("CSV 导入计数不正确：%+v", result)
	}
	// Two resources carry collection identifiers, one carries a tag.
	if result.UnresolvedCollections != 1 {
		t.Errorf("无法恢复集合归属的资源数 %d，预期 1", result.UnresolvedCollections)
	}
	if result.UnresolvedTags != 2 {
		t.Errorf("无法恢复标签归属的资源数 %d，预期 2", result.UnresolvedTags)
	}
	message := result.Message()
	if !strings.Contains(message, "CSV") || !strings.Contains(message, "无法恢复") {
		t.Errorf("导入结果没有说明 CSV 的缺失信息：%q", message)
	}
	page, err := dest.Search(ctx, domain.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Resources) != 2 {
		t.Fatalf("CSV 导入后资源数 %d，预期 2", len(page.Resources))
	}
	for _, resource := range page.Resources {
		if resource.Name == "资料" && (resource.Note != "文件备注" || resource.Status != domain.StatusUnknown) {
			t.Errorf("CSV 资源字段没有往返：%+v", resource)
		}
	}

	// Importing the same CSV back into its own library keeps the memberships
	// whose identifiers still exist.
	same, err := source.ImportCSV(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	if same.ResourcesCreated != 0 || same.ResourcesReused != 2 {
		t.Errorf("同一收藏库重复导入计数不正确：%+v", same)
	}
	if same.UnresolvedCollections != 0 || same.UnresolvedTags != 0 {
		t.Errorf("同一收藏库可解析的归属被报告为缺失：%+v", same)
	}
}

func TestBookmarkHTMLKeepsTitleAddressAndFolderHierarchy(t *testing.T) {
	ctx := context.Background()
	lib, _ := newLibrary(t)
	html := `<!DOCTYPE NETSCAPE-Bookmark-file-1>
<META HTTP-EQUIV="Content-Type" CONTENT="text/html; charset=UTF-8">
<TITLE>Bookmarks</TITLE>
<H1>Bookmarks</H1>
<DL><p>
    <DT><H3 ADD_DATE="1700000000">工作</H3>
    <DL><p>
        <DT><H3>项目</H3>
        <DL><p>
            <DT><A HREF="https://example.com/a" ADD_DATE="1">项目 A</A>
        </DL><p>
        <DT><A HREF="https://example.com/b">资料 B</A>
    </DL><p>
    <DT><A HREF="https://example.com/root">根链接</A>
    <DT><A HREF="javascript:void(0)">脚本</A>
</DL><p>`
	path := filepath.Join(t.TempDir(), "bookmarks.html")
	if err := os.WriteFile(path, []byte(html), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := lib.ImportBookmarks(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if result.ResourcesCreated != 3 || result.Skipped != 1 {
		t.Errorf("书签导入计数不正确：%+v", result)
	}
	if result.CollectionsCreated != 2 {
		t.Errorf("书签文件夹没有导入：%+v", result)
	}
	page, err := lib.Search(ctx, domain.Query{})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]domain.Resource{}
	for _, resource := range page.Resources {
		byName[resource.Name] = resource
	}
	a, ok := byName["项目 A"]
	if !ok {
		t.Fatalf("书签 A 没有标题：%+v", byName)
	}
	if a.URI != "https://example.com/a" {
		t.Errorf("书签地址不正确：%q", a.URI)
	}
	collections, err := lib.CollectionsOf(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(collections) != 2 {
		t.Fatalf("书签 A 的文件夹层次丢失：%+v", collections)
	}
	names := map[string]bool{}
	for _, collection := range collections {
		names[collection.Name] = true
	}
	if !names["工作"] || !names["项目"] {
		t.Errorf("书签文件夹名称不正确：%+v", collections)
	}
	if b, ok := byName["资料 B"]; !ok {
		t.Errorf("书签 B 没有导入：%+v", byName)
	} else if collections, err := lib.CollectionsOf(ctx, b.ID); err != nil || len(collections) != 1 {
		t.Errorf("书签 B 的文件夹层次不正确：%+v, %v", collections, err)
	}
	if root, ok := byName["根链接"]; !ok {
		t.Errorf("根书签没有导入：%+v", byName)
	} else if collections, err := lib.CollectionsOf(ctx, root.ID); err != nil || len(collections) != 0 {
		t.Errorf("根书签不应属于文件夹：%+v, %v", collections, err)
	}

	// Importing again reuses links and folders, and a hand-made name/note is
	// never overwritten.
	b := byName["资料 B"]
	if _, err := lib.Edit(ctx, b.ID, "手写名称", "手写备注"); err != nil {
		t.Fatal(err)
	}
	again, err := lib.ImportBookmarks(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if again.ResourcesCreated != 0 || again.ResourcesReused != 3 {
		t.Errorf("重复导入书签计数不正确：%+v", again)
	}
	if again.CollectionsCreated != 0 {
		t.Errorf("重复导入创建了重复文件夹：%+v", again)
	}
	stored, err := lib.Get(ctx, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Name != "手写名称" || stored.Note != "手写备注" {
		t.Errorf("重复导入覆盖了名称或备注：%+v", stored)
	}
}

func TestImportRefusesForeignAndFutureDocuments(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cases := map[string]string{
		"not-json.json":  `{"format":"other","version":1,"resources":[]}`,
		"future.json":    `{"format":"larder-export","version":99,"resources":[]}`,
		"plain.json":     `hello`,
		"bad-header.csv": "name,note\n甲,乙\n",
	}
	for name, contents := range cases {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		lib, _ := newLibrary(t)
		var err error
		if strings.HasSuffix(name, ".csv") {
			_, err = lib.ImportCSV(ctx, path)
		} else {
			_, err = lib.ImportJSON(ctx, path)
		}
		if err == nil {
			t.Errorf("%s 没有拒绝：%v", name, err)
		}
	}
}
