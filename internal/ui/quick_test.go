package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"
	. "github.com/wyl001/larder/internal/store"

	goui "github.com/egoist/mygo/ui"
)

// quickHarness runs the quick-capture window without a native window, the
// same way the main window's tests do.
type quickHarness struct {
	quick  *Quick
	queue  *updates
	tester *goui.Tester
	dir    string
	db     *Store
	hidden int // how many times the window asked to hide

	mu        sync.Mutex
	clipboard int // how many times the clipboard was read
	clipText  string
	chooser   func(kind domain.Type) (string, error)
}

func newQuickHarness(t *testing.T) *quickHarness {
	t.Helper()
	path := filepath.Join(t.TempDir(), "library.db")
	database, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Error(err)
		}
	})
	queue := &updates{}
	h := &quickHarness{queue: queue, dir: t.TempDir(), db: database}
	h.quick = &Quick{
		Library: service.New(database),
		Publish: queue.push,
		Live:    func() bool { return true },
		Context: context.Background(),
		Hide:    func() { h.mu.Lock(); h.hidden++; h.mu.Unlock() },
		Choose: func(kind domain.Type) (string, error) {
			if h.chooser != nil {
				return h.chooser(kind)
			}
			return "", nil
		},
		ReadClipboard: func() string {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.clipboard++
			return h.clipText
		},
	}
	h.quick.setType(domain.TypeURL)
	h.tester = goui.NewTester(h.quick.View, 520, 460)
	t.Cleanup(func() {
		if u := h.tester.Untracked(); len(u) > 0 {
			t.Errorf("视图正文里读到的信号不会被跟随：%v", u)
		}
		if w := h.tester.OwnedWrites(); len(w) > 0 {
			t.Errorf("视图正文或在 effect 里写信号：%v", w)
		}
	})
	h.settle(t)
	return h
}

func (h *quickHarness) settle(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	idle := 0
	for {
		h.queue.drain()
		if h.quick.Busy.Peek() {
			idle = 0
			if time.Now().After(deadline) {
				t.Fatal("快速窗口的后台任务没有完成")
			}
			time.Sleep(2 * time.Millisecond)
			continue
		}
		h.tester.Frame()
		h.queue.drain()
		if h.quick.Busy.Peek() {
			idle = 0
			continue
		}
		idle++
		if idle >= 2 {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

func (h *quickHarness) clipboardReads() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.clipboard
}

func (h *quickHarness) hideCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.hidden
}

func (h *quickHarness) typeInto(t *testing.T, label, text string) {
	t.Helper()
	if _, ok := h.tester.Find(label); !ok {
		t.Fatalf("找不到 %q：%q", label, h.tester.Texts())
	}
	if err := h.tester.Click(label); err != nil {
		t.Fatal(err)
	}
	h.tester.Type(text)
	h.settle(t)
}

// TestQuickOpeningNeverReadsTheClipboard is the boundary requirement 07 asks
// for: summoning the window, drawing it and app start must not touch the
// clipboard, so a secret copied elsewhere is not read behind the user's back.
func TestQuickOpeningNeverReadsTheClipboard(t *testing.T) {
	h := newQuickHarness(t)
	h.mu.Lock()
	h.clipText = "https://secret.example/path"
	h.mu.Unlock()

	h.quick.Open()
	h.settle(t)
	// Several frames, a type switch and an empty save attempt still must not
	// read the clipboard.
	h.tester.Frame()
	h.quick.Draft.Type.Set(domain.TypeFile)
	h.settle(t)
	h.quick.Draft.Type.Set(domain.TypeURL)
	h.quick.save()
	h.settle(t)

	if reads := h.clipboardReads(); reads != 0 {
		t.Fatalf("呼出、绘制或启动时读取了剪贴板 %d 次", reads)
	}
	if h.quick.Draft.URL.Peek() != "" {
		t.Fatalf("网址被预填为 %q", h.quick.Draft.URL.Peek())
	}
}

// TestQuickPasteIsTheOnlyClipboardRead proves the other half of the same
// boundary: the user's own paste does read it, and does fill the field.
func TestQuickPasteIsTheOnlyClipboardRead(t *testing.T) {
	h := newQuickHarness(t)
	h.mu.Lock()
	h.clipText = "  https://example.com/a  "
	h.mu.Unlock()

	if err := h.tester.Click("粘贴"); err != nil {
		t.Fatal(err)
	}
	h.settle(t)

	if reads := h.clipboardReads(); reads != 1 {
		t.Fatalf("点击粘贴读取剪贴板 %d 次，预期 1 次", reads)
	}
	if h.quick.Draft.URL.Peek() != "https://example.com/a" {
		t.Fatalf("粘贴的网址为 %q", h.quick.Draft.URL.Peek())
	}
}

func TestQuickSaveURLHidesWindowAndClearsFields(t *testing.T) {
	h := newQuickHarness(t)
	h.quick.Draft.URL.Set("https://example.com/docs")
	h.quick.Draft.Name.Set("接口文档")
	h.quick.Draft.Note.Set("下周一评审")
	h.quick.Draft.Tags.Set("工作 文档")
	var reported []string
	h.quick.OnSaved = func(message string) { reported = append(reported, message) }
	h.quick.save()
	h.settle(t)

	if h.hideCount() != 1 {
		t.Fatalf("保存成功后没有收起窗口：%d", h.hideCount())
	}
	if len(reported) != 1 || !strings.Contains(reported[0], "已保存") {
		t.Fatalf("保存提示为 %q", reported)
	}
	// The form is cleared for the next save; the window itself no longer
	// carries a status, because it hides on success.
	if h.quick.Message.Peek() != "" {
		t.Fatalf("成功后窗口仍显示状态：%q", h.quick.Message.Peek())
	}
	if h.quick.Draft.URL.Peek() != "" || h.quick.Draft.Name.Peek() != "" || h.quick.Draft.Note.Peek() != "" || h.quick.Draft.Tags.Peek() != "" {
		t.Fatalf("保存后字段没有清空：%+v", h.quick)
	}
	saved, err := h.quick.Library.Get(context.Background(), firstResourceID(t, h.quick.Library))
	if err != nil {
		t.Fatal(err)
	}
	if saved.Name != "接口文档" || saved.Note != "下周一评审" {
		t.Fatalf("保存的记录不正确：%+v", saved)
	}
}

func firstResourceID(t *testing.T, library *service.Library) string {
	t.Helper()
	page, err := library.Search(context.Background(), domain.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Resources) == 0 {
		t.Fatal("库里没有记录")
	}
	return page.Resources[0].ID
}

func TestQuickSaveFailureKeepsWindowAndInput(t *testing.T) {
	h := newQuickHarness(t)
	h.quick.Draft.URL.Set("not a url")
	h.quick.Draft.Name.Set("保留的标题")
	h.quick.save()
	h.settle(t)

	if h.hideCount() != 0 {
		t.Fatalf("保存失败却收起了窗口：%d", h.hideCount())
	}
	if !strings.Contains(h.quick.Message.Peek(), "失败") {
		t.Fatalf("失败原因没有显示：%q", h.quick.Message.Peek())
	}
	if h.quick.Draft.URL.Peek() != "not a url" || h.quick.Draft.Name.Peek() != "保留的标题" {
		t.Fatalf("失败后输入被清空：%+v", h.quick)
	}
}

func TestQuickSaveDuplicateReusesRecordWithoutOverwritingTitle(t *testing.T) {
	h := newQuickHarness(t)
	ctx := context.Background()
	var reported []string
	h.quick.OnSaved = func(message string) { reported = append(reported, message) }
	h.quick.Draft.URL.Set("https://example.com/same")
	h.quick.Draft.Name.Set("原标题")
	h.quick.Draft.Note.Set("原备注")
	h.quick.save()
	h.settle(t)

	// Saving the same address again with a different title keeps the stored
	// title and note, and says the record was reused.
	h.quick.Draft.URL.Set("https://example.com/same")
	h.quick.Draft.Name.Set("新标题")
	h.quick.Draft.Note.Set("新备注")
	h.quick.save()
	h.settle(t)

	if len(reported) != 2 || !strings.Contains(reported[1], "复用") {
		t.Fatalf("重复收藏没有提示复用：%q", reported)
	}
	page, err := h.quick.Library.Search(ctx, domain.Query{Keyword: "example.com/same"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Resources) != 1 {
		t.Fatalf("重复收藏产生了 %d 条记录", len(page.Resources))
	}
	if page.Resources[0].Name != "原标题" || page.Resources[0].Note != "原备注" {
		t.Fatalf("重复收藏覆盖了原标题或备注：%+v", page.Resources[0])
	}
}

func TestQuickSaveAddsCollectionsAndTags(t *testing.T) {
	h := newQuickHarness(t)
	ctx := context.Background()
	created, err := h.quick.Library.CreateCollection(ctx, "", "项目甲")
	if err != nil {
		t.Fatal(err)
	}
	h.quick.Open()
	h.settle(t)
	// The picker lists the collection the service knows.
	found := false
	for _, collection := range flattenCollections(h.quick.Choices, nil) {
		if collection.ID == created.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("呼出时没有读取集合列表：%+v", h.quick.Choices)
	}
	h.quick.Draft.URL.Set("https://example.com/organized")
	h.quick.Draft.Collections.Set([]string{created.ID})
	h.quick.Draft.Tags.Set("工作 资料")
	h.quick.save()
	h.settle(t)

	page, err := h.quick.Library.Search(ctx, domain.Query{CollectionID: created.ID, TagID: tagIDByName(t, h.quick.Library, "工作")})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Resources) != 1 {
		t.Fatalf("集合与标签没有写入：%+v", page.Resources)
	}
}

func tagIDByName(t *testing.T, library *service.Library, name string) string {
	t.Helper()
	tags, err := library.Tags(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, tag := range tags {
		if tag.Name == name {
			return tag.ID
		}
	}
	t.Fatalf("没有标签 %q：%+v", name, tags)
	return ""
}

func TestQuickChooseLocalFileFillsPath(t *testing.T) {
	h := newQuickHarness(t)
	path := filepath.Join(h.dir, "报告.pdf")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.chooser = func(kind domain.Type) (string, error) {
		if kind != domain.TypeFile {
			t.Errorf("挑选的是 %s，预期文件", kind)
		}
		return path, nil
	}
	h.quick.Draft.Type.Set(domain.TypeFile)
	h.settle(t)
	if err := h.tester.Click("选择…"); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	if h.quick.Draft.Path.Peek() != path {
		t.Fatalf("选择后路径为 %q", h.quick.Draft.Path.Peek())
	}
	h.quick.save()
	h.settle(t)
	if h.hideCount() != 1 {
		t.Fatalf("选择文件后保存没有收起窗口：%d", h.hideCount())
	}
}

func TestQuickCanceledDialogKeepsForm(t *testing.T) {
	h := newQuickHarness(t)
	h.chooser = func(domain.Type) (string, error) { return "", nil }
	h.quick.Draft.Type.Set(domain.TypeFile)
	h.quick.Draft.Path.Set("/kept/报告.pdf")
	h.settle(t)
	if err := h.tester.Click("选择…"); err != nil {
		t.Fatal(err)
	}
	h.settle(t)
	if h.quick.Draft.Path.Peek() != "/kept/报告.pdf" {
		t.Fatalf("取消选择后路径变成 %q", h.quick.Draft.Path.Peek())
	}
	if h.quick.Message.Peek() != "" {
		t.Fatalf("取消选择被当成失败：%q", h.quick.Message.Peek())
	}
}

func TestQuickReopeningKeepsTheDraft(t *testing.T) {
	h := newQuickHarness(t)
	h.quick.Draft.URL.Set("https://example.com/draft")
	h.quick.Draft.Name.Set("未完成的草稿")
	h.quick.Open()
	h.settle(t)
	h.quick.Open()
	h.settle(t)
	if h.quick.Draft.URL.Peek() != "https://example.com/draft" || h.quick.Draft.Name.Peek() != "未完成的草稿" {
		t.Fatalf("再次呼出清空了输入：%+v", h.quick)
	}
}

// TestQuickLateResultDoesNotPublishAfterClose is the same rule the main
// window follows: a save whose result arrives after the window is gone is
// dropped, and nothing is written into a dead window.
func TestQuickLateResultDoesNotPublishAfterClose(t *testing.T) {
	h := newQuickHarness(t)
	h.quick.Draft.URL.Set("https://example.com/late")
	release := make(chan struct{})
	started := make(chan struct{})
	go func() {
		_ = h.db.Access(context.Background(), func(*Session) error {
			close(started)
			<-release
			return nil
		})
	}()
	<-started
	h.quick.save()
	// The window goes away while the save is still queued behind the gate.
	h.quick.Live = func() bool { return false }
	hides := h.hideCount()
	var reported []string
	h.quick.OnSaved = func(message string) { reported = append(reported, message) }
	close(release)
	h.queue.drain()
	if h.hideCount() != hides {
		t.Fatalf("窗口销毁后仍执行了收起：%d", h.hideCount())
	}
	if h.quick.Message.Peek() != "" || len(reported) != 0 {
		t.Fatalf("窗口销毁后仍发布了结果：%q reported=%v", h.quick.Message.Peek(), reported)
	}
}

// TestQuickSuccessNoticeReachesTheMainWindow proves requirement 07's
// "提示已收藏": the quick window hides itself on success, so the message it
// reports is what the user actually sees.
func TestQuickSuccessNoticeReachesTheMainWindow(t *testing.T) {
	h := newQuickHarness(t)
	var reported []string
	h.quick.OnSaved = func(message string) { reported = append(reported, message) }
	h.quick.Draft.URL.Set("https://example.com/notice")
	h.quick.save()
	h.settle(t)
	if len(reported) != 1 || !strings.Contains(reported[0], "已保存") {
		t.Fatalf("首保存没有报告成功提示：%v", reported)
	}
	h.quick.Draft.URL.Set("https://example.com/notice")
	h.quick.save()
	h.settle(t)
	if len(reported) != 2 || !strings.Contains(reported[1], "复用") {
		t.Fatalf("重复保存没有报告复用提示：%v", reported)
	}
}

// TestMainWindowReportsMissingShortcutAndTray proves requirement 07's "注册
// 失败有明确反馈" and requirement 10's fallback: when the key or the tray
// icon is unavailable, the main window says so instead of a feature that
// silently does nothing.
func TestMainWindowReportsMissingShortcutAndTray(t *testing.T) {
	h := newHarness(t)
	h.app.ShortcutError.Set(errors.New("快捷键已被其他应用占用"))
	h.app.TrayError.Set(errors.New("托盘不可用"))
	h.tester.Frame()
	if !h.tester.HasText("全局快捷键已被占用，请用「快速收藏」按钮") {
		t.Errorf("没有提示快捷键不可用：%q", h.tester.Texts())
	}
	if !h.tester.HasText("托盘图标不可用，可用快捷键或再次启动恢复窗口") {
		t.Errorf("没有提示托盘不可用：%q", h.tester.Texts())
	}
}

// TestQuickDuplicateSaveAddsWithoutLosingExistingClassification is the rule
// requirement 01 states for a second save: it may add collections and tags,
// never drop the ones the record already had. SetResourceCollections and
// SetResourceTags replace the whole set, so the quick window must merge.
func TestQuickDuplicateSaveAddsWithoutLosingExistingClassification(t *testing.T) {
	h := newQuickHarness(t)
	ctx := context.Background()
	first, err := h.quick.Library.CreateCollection(ctx, "", "集合甲")
	if err != nil {
		t.Fatal(err)
	}
	second, err := h.quick.Library.CreateCollection(ctx, "", "集合乙")
	if err != nil {
		t.Fatal(err)
	}
	h.quick.Draft.URL.Set("https://example.com/merge")
	h.quick.Draft.Collections.Set([]string{first.ID})
	h.quick.Draft.Tags.Set("原有标签")
	h.quick.save()
	h.settle(t)

	// A second save of the same reference picks a different collection and
	// a different tag.
	h.quick.Draft.URL.Set("https://example.com/merge")
	h.quick.Draft.Collections.Set([]string{second.ID})
	h.quick.Draft.Tags.Set("新增标签")
	h.quick.save()
	h.settle(t)

	if h.hideCount() != 2 {
		t.Fatalf("两次保存后收起次数为 %d", h.hideCount())
	}
	page, err := h.quick.Library.Search(ctx, domain.Query{Keyword: "example.com/merge"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Resources) != 1 {
		t.Fatalf("记录数为 %d：%+v", len(page.Resources), page.Resources)
	}
	id := page.Resources[0].ID
	members, err := h.quick.Library.CollectionsOf(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, collection := range members {
		got[collection.Name] = true
	}
	if !got["集合甲"] || !got["集合乙"] {
		t.Fatalf("重复保存丢失了原有集合：%v", got)
	}
	tags, err := h.quick.Library.TagsOf(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tag := range tags {
		names[tag.Name] = true
	}
	if !names["原有标签"] || !names["新增标签"] {
		t.Fatalf("重复保存丢失了原有标签：%v", names)
	}
}

// TestQuickSaveWithoutClassificationKeepsExistingOnes guards the other half:
// saving a known reference without picking anything must not clear what the
// record already belongs to.
func TestQuickSaveWithoutClassificationKeepsExistingOnes(t *testing.T) {
	h := newQuickHarness(t)
	ctx := context.Background()
	collection, err := h.quick.Library.CreateCollection(ctx, "", "保留集合")
	if err != nil {
		t.Fatal(err)
	}
	h.quick.Draft.URL.Set("https://example.com/keep")
	h.quick.Draft.Collections.Set([]string{collection.ID})
	h.quick.Draft.Tags.Set("保留标签")
	h.quick.save()
	h.settle(t)

	h.quick.Draft.URL.Set("https://example.com/keep")
	h.quick.Draft.Collections.Set(nil)
	h.quick.Draft.Tags.Set("")
	h.quick.save()
	h.settle(t)

	page, err := h.quick.Library.Search(ctx, domain.Query{Keyword: "example.com/keep"})
	if err != nil {
		t.Fatal(err)
	}
	id := page.Resources[0].ID
	members, err := h.quick.Library.CollectionsOf(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != 1 {
		t.Fatalf("空选择清掉了已有集合：%+v", members)
	}
	tags, err := h.quick.Library.TagsOf(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 1 {
		t.Fatalf("空选择清掉了已有标签：%+v", tags)
	}
}

// TestQuickChoosesImageAndVideo covers requirement 01 in the quick window: the
// two media kinds pick a file of their own type and save as that type.
func TestQuickChoosesImageAndVideo(t *testing.T) {
	for _, tc := range []struct {
		kind domain.Type
		file string
	}{
		{domain.TypeImage, "配图.png"},
		{domain.TypeVideo, "片段.mp4"},
	} {
		h := newQuickHarness(t)
		path := filepath.Join(h.dir, tc.file)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		asked := domain.Type("")
		h.chooser = func(kind domain.Type) (string, error) {
			asked = kind
			return path, nil
		}
		h.quick.Draft.Type.Set(tc.kind)
		h.settle(t)
		if err := h.tester.Click("选择…"); err != nil {
			t.Fatal(err)
		}
		h.settle(t)
		if asked != tc.kind {
			t.Fatalf("%s 请求的类型为 %s", tc.kind, asked)
		}
		h.quick.save()
		h.settle(t)
		if h.quick.Message.Peek() != "" {
			t.Fatalf("%s 保存失败：%s", tc.kind, h.quick.Message.Peek())
		}
		if h.hideCount() != 1 {
			t.Fatalf("%s 保存后没有收起窗口", tc.kind)
		}
	}
}

// TestQuickSavesARepositoryAsARepository covers the sixth kind: the address is
// saved with the type the user chose, and the record keeps it.
func TestQuickSavesARepositoryAsARepository(t *testing.T) {
	h := newQuickHarness(t)
	h.quick.Draft.Type.Set(domain.TypeGitRepo)
	h.quick.Draft.URL.Set("https://gitlab.com/example/project")
	h.settle(t)
	h.quick.save()
	h.settle(t)
	if h.quick.Message.Peek() != "" {
		t.Fatalf("保存失败：%s", h.quick.Message.Peek())
	}
	list, err := service.New(h.db).Search(context.Background(), domain.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Resources) != 1 || list.Resources[0].Type != domain.TypeGitRepo {
		t.Fatalf("保存下来的记录为 %+v", list.Resources)
	}
}

// TestQuickOffersEveryKindInTheTypePicker keeps the picker in step with the
// kinds the service accepts: a kind with no radio button cannot be chosen.
func TestQuickOffersEveryKindInTheTypePicker(t *testing.T) {
	h := newQuickHarness(t)
	h.settle(t)
	for _, kind := range []domain.Type{
		domain.TypeURL, domain.TypeGitRepo, domain.TypeFile,
		domain.TypeFolder, domain.TypeImage, domain.TypeVideo,
	} {
		if !h.tester.HasText(kind.String()) {
			t.Errorf("快速窗口没有「%s」选项：%q", kind, h.tester.Texts())
		}
	}
}

// TestQuickReusesChoicesUntilInvalidated guards the tree read: summoning the
// window twice without a library change must not read the collection tree
// twice, and an invalidation must make the next summon read it again.
func TestQuickReusesChoicesUntilInvalidated(t *testing.T) {
	h := newQuickHarness(t)
	ctx := context.Background()
	if _, err := h.quick.Library.CreateCollection(ctx, "", "第一次"); err != nil {
		t.Fatal(err)
	}
	h.quick.Open()
	h.settle(t)
	if got := len(flattenCollections(h.quick.Choices, nil)); got != 1 {
		t.Fatalf("首次呼出读到 %d 个集合，预期 1", got)
	}

	// A change behind the window does not cost a read while the list is valid.
	if _, err := h.quick.Library.CreateCollection(ctx, "", "第二次"); err != nil {
		t.Fatal(err)
	}
	h.quick.Open()
	h.settle(t)
	if got := len(flattenCollections(h.quick.Choices, nil)); got != 1 {
		t.Fatalf("重新呼出重读了集合列表：%d 个，预期复用旧值 1", got)
	}

	h.quick.InvalidateChoices()
	h.quick.Open()
	h.settle(t)
	if got := len(flattenCollections(h.quick.Choices, nil)); got != 2 {
		t.Fatalf("失效后读到 %d 个集合，预期 2", got)
	}
}
