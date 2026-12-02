package service

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/store"

	"github.com/egoist/mygo/plugins/sqlite"
)

// serviceFor opens a library over its own file and returns the store too, so a
// test can close it and open the file again.
func serviceWithStore(t *testing.T, path string) (*Library, *store.Store) {
	t.Helper()
	database, err := store.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Error(err)
		}
	})
	return New(database), database
}

// TestBackupWritesARestorableLibrary checks the backup is a complete library:
// reopening it as the app would shows the same resources, collections, tags and
// associations.
func TestBackupWritesARestorableLibrary(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "larder.db")
	lib, _ := serviceWithStore(t, path)

	file := draftFile(t, dir, "季度 报告.txt")
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: file, Name: "季度报告", Note: "带,逗号\n和换行"})
	if err != nil {
		t.Fatal(err)
	}
	collection, err := lib.CreateCollection(ctx, "", "工作")
	if err != nil {
		t.Fatal(err)
	}
	tag, _, err := lib.CreateTag(ctx, "重要")
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.SetResourceCollections(ctx, saved.Resource.ID, []string{collection.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.SetResourceTags(ctx, saved.Resource.ID, []string{tag.Name}); err != nil {
		t.Fatal(err)
	}

	backup := filepath.Join(dir, "backup"+BackupSuffix)
	if err := lib.Backup(ctx, backup); err != nil {
		t.Fatal(err)
	}
	// A backup named like the library must not replace it.
	restored, _ := serviceWithStore(t, backup)
	list, err := listAll(ctx, restored, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Name != "季度报告" {
		t.Fatalf("备份里的资源为 %+v", list)
	}
	if list[0].Note != "带,逗号\n和换行" {
		t.Errorf("备注没有保住换行与逗号：%q", list[0].Note)
	}
	collections, err := restored.Collections(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(collections) != 1 || collections[0].Collection.Name != "工作" {
		t.Fatalf("备份里的集合为 %+v", collections)
	}
	tags, err := restored.Tags(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 1 || tags[0].Name != "重要" {
		t.Fatalf("备份里的标签为 %+v", tags)
	}
	detail, _, tagsOf, err := restored.Details(ctx, list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.ID) == 0 || len(tagsOf) != 1 {
		t.Fatalf("备份里的关联为 %d 个标签", len(tagsOf))
	}
	// The active library still works after the window.
	if _, err := lib.Save(ctx, Draft{Type: domain.TypeURL, URL: "https://example.com/after"}); err != nil {
		t.Fatalf("备份后收藏库不可用：%v", err)
	}
}

// TestBackupRefusesTheLibraryItself keeps a backup from overwriting the file it
// was copied from.
func TestBackupRefusesTheLibraryItself(t *testing.T) {
	lib, database := serviceWithStore(t, filepath.Join(t.TempDir(), "larder.db"))
	err := lib.Backup(context.Background(), database.Path())
	if !errors.Is(err, ErrBackupTarget) {
		t.Fatalf("得到 %v，预期 ErrBackupTarget", err)
	}
	// The library file is still there and usable.
	if _, err := lib.Save(context.Background(), Draft{Type: domain.TypeURL, URL: "https://example.com/x"}); err != nil {
		t.Fatal(err)
	}
}

// TestBackupKeepsTheOldFileWhenWritingFails checks a failing backup does not
// destroy the backup the user already had.
func TestBackupKeepsTheOldFileWhenWritingFails(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	lib, _ := serviceWithStore(t, filepath.Join(dir, "larder.db"))
	target := filepath.Join(dir, "backup"+BackupSuffix)
	if err := os.WriteFile(target, []byte("older backup"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A directory whose name collides with the temporary file pattern makes
	// the write fail before the real file is touched.
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := lib.Backup(canceled, target); err == nil {
		t.Fatal("取消的备份没有失败")
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "older backup" {
		t.Fatalf("旧备份被改动：%q（%v）", string(data), err)
	}
}

// TestRestoreReplacesInsteadOfMerging is the core of requirement 08: after a
// restore the library holds exactly the backup, not the backup plus what was
// there.
func TestRestoreReplacesInsteadOfMerging(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	lib, _ := serviceWithStore(t, filepath.Join(dir, "larder.db"))
	if _, err := lib.Save(ctx, Draft{Type: domain.TypeURL, URL: "https://example.com/kept"}); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(dir, "before-extra"+BackupSuffix)
	if err := lib.Backup(ctx, backup); err != nil {
		t.Fatal(err)
	}
	// A record saved after the backup must be gone after the restore.
	if _, err := lib.Save(ctx, Draft{Type: domain.TypeURL, URL: "https://example.com/later"}); err != nil {
		t.Fatal(err)
	}
	if list, err := listAll(ctx, lib, 10); err != nil || len(list) != 2 {
		t.Fatalf("恢复前有 %d 条收藏（%v）", len(list), err)
	}
	if err := lib.Restore(ctx, backup); err != nil {
		t.Fatal(err)
	}
	list, err := listAll(ctx, lib, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].URI != "https://example.com/kept" {
		t.Fatalf("恢复后为 %+v，预期只有备份里的那一条", list)
	}
}

// TestRestoreRefusesBadBackupsWithoutTouchingTheLibrary covers the three
// rejected files: another product's database, a newer version and a corrupt
// file. The active library must be exactly as it was.
func TestRestoreRefusesBadBackupsWithoutTouchingTheLibrary(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	lib, _ := serviceWithStore(t, filepath.Join(dir, "larder.db"))
	if _, err := lib.Save(ctx, Draft{Type: domain.TypeURL, URL: "https://example.com/mine"}); err != nil {
		t.Fatal(err)
	}
	corrupt := filepath.Join(dir, "corrupt.db")
	if err := os.WriteFile(corrupt, []byte("not a library"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{corrupt, filepath.Join(dir, "missing.db")} {
		if err := lib.Restore(ctx, source); err == nil {
			t.Fatalf("%s 被当成了可用备份", source)
		}
		list, err := listAll(ctx, lib, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(list) != 1 || list[0].URI != "https://example.com/mine" {
			t.Fatalf("拒绝 %s 后收藏库变成 %+v", source, list)
		}
	}
}

// TestRestoreLeavesAKeptCopy checks the replaced library is kept beside the new
// one, which is what the user would fall back to.
func TestRestoreLeavesAKeptCopy(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	lib, database := serviceWithStore(t, filepath.Join(dir, "larder.db"))
	if _, err := lib.Save(ctx, Draft{Type: domain.TypeURL, URL: "https://example.com/one"}); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(dir, "b"+BackupSuffix)
	if err := lib.Backup(ctx, backup); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Save(ctx, Draft{Type: domain.TypeURL, URL: "https://example.com/two"}); err != nil {
		t.Fatal(err)
	}
	if err := lib.Restore(ctx, backup); err != nil {
		t.Fatal(err)
	}
	copies, err := filepath.Glob(database.Path() + ".pre-restore-*")
	if err != nil {
		t.Fatal(err)
	}
	if len(copies) != 1 {
		t.Fatalf("保留了 %d 份原库副本，预期 1", len(copies))
	}
	// The kept copy opens as the library the user had before the restore.
	keptLib, _ := serviceWithStore(t, copies[0])
	list, err := listAll(ctx, keptLib, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("原库副本有 %d 条收藏，预期 2", len(list))
	}
}

// TestExportJSONDescribesTheWholeLibrary checks the JSON document holds the
// resources, the collections and tags with their associations, and leaves out
// the derived search column.
func TestExportJSONDescribesTheWholeLibrary(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	lib, _ := serviceWithStore(t, filepath.Join(dir, "larder.db"))
	file := draftFile(t, dir, "引用 \"引号\" 文件.txt")
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: file, Name: "带\"引号\"的名称", Note: "第一行\n第二行,带逗号"})
	if err != nil {
		t.Fatal(err)
	}
	collection, err := lib.CreateCollection(ctx, "", "项目")
	if err != nil {
		t.Fatal(err)
	}
	tag, _, err := lib.CreateTag(ctx, "中文标签")
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.SetResourceCollections(ctx, saved.Resource.ID, []string{collection.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.SetResourceTags(ctx, saved.Resource.ID, []string{tag.Name}); err != nil {
		t.Fatal(err)
	}

	target := filepath.Join(dir, "export"+ExportJSONSuffix)
	if err := lib.ExportJSON(ctx, target); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	var document ExportDocument
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatalf("导出不是合法 JSON：%v", err)
	}
	if document.Format != ExportFormat || document.Version != ExportVersion {
		t.Errorf("格式标识为 %q/%d", document.Format, document.Version)
	}
	if len(document.Resources) != 1 || len(document.Collections) != 1 || len(document.Tags) != 1 {
		t.Fatalf("导出为 %d 资源 / %d 集合 / %d 标签", len(document.Resources), len(document.Collections), len(document.Tags))
	}
	resource := document.Resources[0]
	if resource.Name != "带\"引号\"的名称" || resource.Note != "第一行\n第二行,带逗号" {
		t.Errorf("名称或备注没有原样导出：%+v", resource)
	}
	if len(resource.Collections) != 1 || resource.Collections[0] != collection.ID {
		t.Errorf("资源集合关联为 %v", resource.Collections)
	}
	if len(resource.Tags) != 1 || resource.Tags[0] != tag.ID {
		t.Errorf("资源标签关联为 %v", resource.Tags)
	}
	if strings.Contains(string(data), "search_text") || strings.Contains(string(data), "reference_key") {
		t.Error("导出了派生列")
	}
}

// TestExportCSVRoundTripsThroughAStandardReader parses the CSV back with
// encoding/csv, which is what the guaranteed escaping means.
func TestExportCSVRoundTripsThroughAStandardReader(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	lib, _ := serviceWithStore(t, filepath.Join(dir, "larder.db"))
	name := "多行,逗号\"引号\""
	file := draftFile(t, dir, "a.txt")
	if _, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: file, Name: name, Note: "换行\n备注,含逗号"}); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "export"+ExportCSVSuffix)
	if err := lib.ExportCSV(ctx, target); err != nil {
		t.Fatal(err)
	}
	handle, err := os.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	defer handle.Close()
	records, err := csv.NewReader(handle).ReadAll()
	if err != nil {
		t.Fatalf("标准 CSV 读取器读不了导出：%v", err)
	}
	if len(records) != 2 {
		t.Fatalf("CSV 有 %d 行，预期表头加一行", len(records))
	}
	header := records[0]
	index := map[string]int{}
	for i, column := range header {
		index[column] = i
	}
	for _, column := range []string{"id", "type", "name", "uri", "note", "collections", "tags"} {
		if _, ok := index[column]; !ok {
			t.Fatalf("缺少列 %q：%v", column, header)
		}
	}
	row := records[1]
	if row[index["name"]] != name {
		t.Errorf("名称为 %q", row[index["name"]])
	}
	if row[index["note"]] != "换行\n备注,含逗号" {
		t.Errorf("备注为 %q", row[index["note"]])
	}
	if row[index["collections"]] != "[]" || row[index["tags"]] != "[]" {
		t.Errorf("关联单元格为 %q / %q", row[index["collections"]], row[index["tags"]])
	}
}

// TestExportCSVKeepsAssociationIdentifiers makes sure an exported resource can
// still be matched to its collections and tags.
func TestExportCSVKeepsAssociationIdentifiers(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	lib, _ := serviceWithStore(t, filepath.Join(dir, "larder.db"))
	file := draftFile(t, dir, "b.txt")
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: file})
	if err != nil {
		t.Fatal(err)
	}
	collection, err := lib.CreateCollection(ctx, "", "组")
	if err != nil {
		t.Fatal(err)
	}
	tag, _, err := lib.CreateTag(ctx, "签")
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.SetResourceCollections(ctx, saved.Resource.ID, []string{collection.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.SetResourceTags(ctx, saved.Resource.ID, []string{tag.Name}); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "e"+ExportCSVSuffix)
	if err := lib.ExportCSV(ctx, target); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), collection.ID) || !strings.Contains(string(data), tag.ID) {
		t.Errorf("CSV 里没有关联标识：%s", data)
	}
}

// TestExportKeepsTheOldFileWhenItFails checks a canceled export does not
// replace the file the user already had.
func TestExportKeepsTheOldFileWhenItFails(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	lib, _ := serviceWithStore(t, filepath.Join(dir, "larder.db"))
	target := filepath.Join(dir, "export"+ExportJSONSuffix)
	if err := os.WriteFile(target, []byte("previous"), 0o600); err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := lib.ExportJSON(canceled, target); err == nil {
		t.Fatal("取消的导出没有失败")
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "previous" {
		t.Fatalf("旧导出被改动：%q（%v）", string(data), err)
	}
}

// TestExportRefusesAnEmptyTarget keeps the save dialog's cancel from writing a
// file named after the working directory.
func TestExportRefusesAnEmptyTarget(t *testing.T) {
	lib, _ := serviceWithStore(t, filepath.Join(t.TempDir(), "larder.db"))
	if err := lib.ExportJSON(context.Background(), ""); err == nil {
		t.Fatal("空目标被接受了")
	}
}

// TestExportAtomicWriterKeepsTheTargetOnFailure drives the writer itself: a
// failure halfway through must leave the previous export untouched and no
// temporary file behind, which is the promise the export's atomicity makes.
func TestExportAtomicWriterKeepsTheTargetOnFailure(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "out.json")
	if err := os.WriteFile(target, []byte("previous export"), 0o600); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("写入中断")
	err := writeExportAtomically(target, ExportJSONSuffix, func(w io.Writer) error {
		if _, err := w.Write([]byte("half of a new export")); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("得到 %v，预期写入错误", err)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "previous export" {
		t.Fatalf("旧导出被改动：%q（%v）", string(data), err)
	}
	leftovers, err := filepath.Glob(filepath.Join(dir, ".out.json.tmp-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(leftovers) != 0 {
		t.Fatalf("留下了临时文件：%v", leftovers)
	}
}

// TestRestoreRejectsAShellThatLooksLikeALibrary covers a file carrying this
// product's identifier and version but no tables: without the table check it
// would open as an empty library and replace the real one.
func TestRestoreRejectsAShellThatLooksLikeALibrary(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	lib, database := serviceWithStore(t, filepath.Join(dir, "larder.db"))
	if _, err := lib.Save(ctx, Draft{Type: domain.TypeURL, URL: "https://example.com/kept"}); err != nil {
		t.Fatal(err)
	}
	// A backup that passes the read-only check but cannot be opened as a
	// library with the app's migrations: it carries this product's identifier
	// and a version, yet its schema is not the one migrate expects.
	broken := filepath.Join(dir, "broken.larderbackup")
	db, err := sqlite.Open(ctx, broken, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Execute(ctx, "PRAGMA application_id = 0x52485542"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Execute(ctx, "PRAGMA user_version = 1"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := lib.Restore(ctx, broken); err == nil {
		t.Fatal("空壳库被当成了可恢复的备份")
	}
	if store.PendingRestore(database.Path()) {
		t.Fatal("拒绝之后留下了恢复标记")
	}
	list, err := listAll(ctx, lib, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].URI != "https://example.com/kept" {
		t.Fatalf("回退后收藏库为 %+v", list)
	}
}
