package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"
	"github.com/wyl001/larder/internal/store"

	goui "github.com/egoist/mygo/ui"
)

// updates stands in for Window.Update: it queues work for the main thread,
// which the test drains before each frame, as the real window posts to the UI
// thread instead of running the callback on the worker.
type updates struct {
	mu  sync.Mutex
	fns []func()
}

func (u *updates) push(fn func()) {
	u.mu.Lock()
	u.fns = append(u.fns, fn)
	u.mu.Unlock()
}

func (u *updates) drain() {
	u.mu.Lock()
	pending := u.fns
	u.fns = nil
	u.mu.Unlock()
	for _, fn := range pending {
		fn()
	}
}

type harness struct {
	app    *App
	queue  *updates
	tester *goui.Tester
	dir    string
	db     *store.Store
}

func newHarness(t *testing.T) *harness {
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
	queue := &updates{}
	app := &App{
		Context: context.Background(),
		Library: service.New(database),
		Query:   DefaultQuery(),
		Ready:   true,
		Live:    func() bool { return true },
		Publish: queue.push,
		Choose:  func(domain.Type) (string, error) { return "", nil },
	}
	tester := goui.NewTester(app.View, 1280, 860)
	h := &harness{app: app, queue: queue, tester: tester, dir: t.TempDir(), db: database}
	// MyGo 1.0 draws a view once, so a value read in a body never updates:
	// the tester reports those reads, and a test fails on them rather than
	// letting a part of the window go quietly stale.
	t.Cleanup(func() {
		if u := tester.Untracked(); len(u) > 0 {
			t.Errorf("视图正文里读到的信号不会被跟随：%v", u)
		}
		if w := tester.OwnedWrites(); len(w) > 0 {
			t.Errorf("视图正文或在 effect 里写信号：%v", w)
		}
		if e := tester.StaticEffects(); len(e) > 0 {
			t.Errorf("第一次就没有读信号的 effect：%v", e)
		}
	})
	waitIdle(t, h)
	return h
}

// waitIdle drains queued publications and runs frames until the app has no
// work left. The reload a completed task starts is part of the same settling
// window, so this waits for it too rather than returning between the task and
// its reload.
func waitIdle(t *testing.T, h *harness) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	idle := 0
	for {
		h.queue.drain()
		if h.app.Busy.Peek() || h.app.Searching.Peek() {
			idle = 0
			if time.Now().After(deadline) {
				t.Fatal("后台任务没有完成")
			}
			time.Sleep(2 * time.Millisecond)
			continue
		}
		// A pending keyword waits for the typing pause; the tester's clock
		// only moves when a test advances it, so move it past the pause and
		// let the frame it wakes start the search, as a real window would.
		if h.app.keywordPending() {
			h.tester.Advance(queryPause)
			continue
		}
		// A frame may itself start work (a click handled during it), so keep
		// going until a frame leaves the app idle and nothing is queued.
		h.tester.Frame()
		h.queue.drain()
		if h.app.Busy.Peek() || h.app.Searching.Peek() || h.app.keywordPending() {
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

// clickFrame clicks a label and waits for the resulting work to settle.
func (h *harness) clickFrame(t *testing.T, label string) {
	t.Helper()
	if err := h.tester.Click(label); err != nil {
		t.Fatalf("点击 %q：%v", label, err)
	}
	waitIdle(t, h)
}

// typeSearch clicks the search field and types text into it, then settles the
// resulting query.
// addFromMenu picks one item of the "添加" menu, which is the one entry every
// new resource starts from. The menu is a popover drawn in the window, so a
// click opens it and another chooses the item.
func (h *harness) addFromMenu(t *testing.T, item string) {
	t.Helper()
	if _, ok := h.tester.Find("添加"); !ok {
		t.Fatal("工具栏里没有添加菜单")
	}
	if err := h.tester.Click("添加"); err != nil {
		t.Fatalf("打开添加菜单：%v", err)
	}
	h.tester.Frame()
	if err := h.tester.Click(item); err != nil {
		t.Fatalf("菜单里没有「%s」：%v（文本：%q）", item, err, h.tester.Texts())
	}
	waitIdle(t, h)
}

func (h *harness) typeSearch(t *testing.T, text string) {
	t.Helper()
	rect, ok := h.tester.Find("搜索收藏")
	if !ok {
		t.Fatalf("找不到搜索框：%q", h.tester.Texts())
	}
	h.tester.ClickAt(goui.Point{X: rect.X + rect.W/2, Y: rect.Y + rect.H/2})
	h.tester.Type(text)
	waitIdle(t, h)
}

func (h *harness) writeFile(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(h.dir, name)
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestEmptyLibraryShowsPlaceholders(t *testing.T) {
	h := newHarness(t)
	if !h.tester.HasText("收藏你的第一个资源") {
		t.Errorf("空状态缺失：%q", h.tester.Texts())
	}
	// The inspector is contextual: with no selection the content area keeps
	// the whole width, and there is no placeholder panel.
	if h.tester.HasText("未选择资源") {
		t.Errorf("空库仍显示未选中检查器：%q", h.tester.Texts())
	}
	if !h.app.InspectorOpen.Peek() {
		t.Error("默认检查器偏好应为展开")
	}
	if !h.tester.HasText("还没有集合") || !h.tester.HasText("还没有标签") {
		t.Errorf("空导航缺失：%q", h.tester.Texts())
	}
}

func TestAddFileThenSelectShowsDetail(t *testing.T) {
	h := newHarness(t)
	path := h.writeFile(t, "三栏 详情.txt")
	h.app.Choose = func(domain.Type) (string, error) { return path, nil }
	h.addFromMenu(t, "文件…")
	if len(h.app.Items) != 1 {
		t.Fatalf("列表不正确：%+v", h.app.Items)
	}
	// The save selects the record, so the detail pane already shows it.
	waitIdle(t, h)
	if h.app.Detail == nil || h.app.Detail.Name != "三栏 详情.txt" {
		t.Fatalf("详情没有跟随选中：%+v", h.app.Detail)
	}
	if !h.tester.HasText("三栏 详情.txt") {
		t.Errorf("名称没有显示：%q", h.tester.Texts())
	}
	if !h.tester.HasText(path) {
		t.Errorf("路径没有显示：%q", h.tester.Texts())
	}
}

func TestNavigationSwitchesScopeAndKeepsSelectionIdentity(t *testing.T) {
	h := newHarness(t)
	filePath := h.writeFile(t, "本地 文件.txt")
	h.app.Choose = func(kind domain.Type) (string, error) {
		if kind != domain.TypeFile {
			t.Fatalf("挑选的是 %s，预期文件", kind)
		}
		return filePath, nil
	}
	h.addFromMenu(t, "文件…")
	h.addFromMenu(t, "网址…")
	// Opening the dialog clears the draft; the address is typed into it.
	h.app.URLDraft.Set("https://example.com/doc")
	h.clickFrame(t, "保存")
	if len(h.app.Items) != 2 {
		t.Fatalf("全部资源应有 2 条：%+v", h.app.Items)
	}

	fileID := ""
	for _, item := range h.app.Items {
		if item.Type == domain.TypeFile {
			fileID = item.ID
		}
	}
	// The URL save selected the URL record; choosing the file type scope must
	// drop a selection that scope does not contain instead of pointing at it.
	h.clickFrame(t, "文件")
	if h.app.Query.Type != domain.TypeFile || h.app.Query.CollectionID != "" || h.app.Query.TagID != "" {
		t.Fatalf("类型筛选未切换：%+v", h.app.Query)
	}
	if len(h.app.Items) != 1 || h.app.Items[0].ID != fileID {
		t.Fatalf("文件范围列表不正确：%+v", h.app.Items)
	}
	if h.app.Chosen.Peek() == fileID && h.app.Detail == nil {
		t.Error("选中记录不在范围内却仍显示详情")
	}
}

func TestSelectionFollowsRecordWhenRowsChange(t *testing.T) {
	h := newHarness(t)
	for _, name := range []string{"甲.txt", "乙.txt"} {
		path := h.writeFile(t, name)
		h.app.Choose = func(domain.Type) (string, error) { return path, nil }
		h.addFromMenu(t, "文件…")
	}
	if len(h.app.Items) != 2 {
		t.Fatalf("准备数据失败：%+v", h.app.Items)
	}
	// Find the record by name rather than by position: the list shows the
	// newest first, so an index would say nothing about identity.
	var target domain.Resource
	for _, item := range h.app.Items {
		if item.Name == "乙.txt" {
			target = item
		}
	}
	if target.ID == "" {
		t.Fatalf("找不到乙.txt：%+v", h.app.Items)
	}
	h.app.selectResource(target.ID)
	waitIdle(t, h)

	// Adding another record reorders the list; the chosen record must still
	// be the same one, by identifier rather than by row number.
	path := h.writeFile(t, "丙.txt")
	h.app.Choose = func(domain.Type) (string, error) { return path, nil }
	h.addFromMenu(t, "文件…")
	if err := h.tester.Click("乙.txt"); err != nil {
		t.Fatalf("点击列表行：%v", err)
	}
	waitIdle(t, h)
	// The clicked row is the one holding target, by identifier rather than by
	// its position among the rows.
	if h.app.Chosen.Peek() != target.ID {
		t.Errorf("点击后选中记录为 %q，预期 %q", h.app.Chosen.Peek(), target.ID)
	}
	if h.app.Detail == nil || h.app.Detail.ID != target.ID {
		t.Fatalf("选择没有跟随记录标识：%+v", h.app.Detail)
	}
}

func TestCollectionCreateAssignAndScope(t *testing.T) {
	h := newHarness(t)
	path := h.writeFile(t, "集合成员.txt")
	h.app.Choose = func(domain.Type) (string, error) { return path, nil }
	h.addFromMenu(t, "文件…")

	if err := h.tester.Click("新建集合"); err != nil {
		t.Fatal(err)
	}
	h.tester.Frame()
	h.app.CollectionName.Set("资料库")
	h.clickFrame(t, "保存")
	if len(h.app.Collections) != 1 || h.app.Collections[0].Collection.Name != "资料库" {
		t.Fatalf("集合没有创建：%+v", h.app.Collections)
	}
	collectionID := h.app.Collections[0].Collection.ID

	// Assign through the dialog.
	if err := h.tester.Click("分配集合…"); err != nil {
		t.Fatal(err)
	}
	h.tester.Frame()
	h.clickFrame(t, "加入 资料库")
	waitIdle(t, h)
	if len(h.app.DetailCollections) != 1 || h.app.DetailCollections[0].ID != collectionID {
		t.Fatalf("分配没有生效：%+v", h.app.DetailCollections)
	}
	// Choosing the collection scope lists the member.
	if err := h.tester.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, h)
	h.clickFrame(t, "资料库")
	if h.app.Query.CollectionID != collectionID {
		t.Fatalf("集合筛选未选中：%+v", h.app.Query)
	}
	if len(h.app.Items) != 1 || h.app.Items[0].Name != "集合成员.txt" {
		t.Fatalf("集合内列表不正确：%+v", h.app.Items)
	}
}

func TestDeleteParentCollectionIsRefusedInWindow(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	root, err := h.app.Library.CreateCollection(ctx, "", "父")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.app.Library.CreateCollection(ctx, root.ID, "子"); err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	waitIdle(t, h)

	err = h.app.Library.DeleteCollection(ctx, root.ID)
	if !errors.Is(err, domain.ErrHasChildren) {
		t.Fatalf("父集合被删除：%v", err)
	}
	if len(h.app.Collections) != 1 || len(h.app.Collections[0].Children) != 1 {
		t.Fatalf("集合树不正确：%+v", h.app.Collections)
	}
}

func TestLongNameAndChinesePathDisplay(t *testing.T) {
	h := newHarness(t)
	long := strings.Repeat("超长名称", 12) + ".txt"
	path := h.writeFile(t, long)
	h.app.Choose = func(domain.Type) (string, error) { return path, nil }
	h.addFromMenu(t, "文件…")
	waitIdle(t, h)
	if !h.tester.HasText(long) {
		t.Errorf("超长名称没有显示：%q", h.tester.Texts())
	}
	if !h.tester.HasText(path) {
		t.Errorf("中文路径没有显示：%q", h.tester.Texts())
	}
}

func TestTagCreatedFromNavigationAppearsAsScope(t *testing.T) {
	h := newHarness(t)
	if err := h.tester.Click("新建标签"); err != nil {
		t.Fatal(err)
	}
	h.tester.Frame()
	h.app.TagName.Set("重要")
	h.clickFrame(t, "保存")
	if len(h.app.Tags) != 1 || h.app.Tags[0].Name != "重要" {
		t.Fatalf("标签没有创建：%+v", h.app.Tags)
	}
	h.clickFrame(t, "#重要")
	if h.app.Query.TagID == "" {
		t.Fatalf("标签筛选未选中：%+v", h.app.Query)
	}
	if len(h.app.Items) != 0 {
		t.Errorf("没有资源的标签范围返回了资源：%+v", h.app.Items)
	}
}

func TestBusyDisablesControlsAndKeepsInput(t *testing.T) {
	h := newHarness(t)
	h.addFromMenu(t, "网址…")
	h.tester.Type("https://example.com/keep")

	h.app.Busy.Set(true)
	if err := h.tester.Click("保存"); err != nil {
		t.Fatal(err)
	}
	h.tester.Frame()
	if !h.app.AddingURL.Peek() {
		t.Error("保存没开始时对话框却关闭了")
	}
	if h.app.URLDraft.Peek() != "https://example.com/keep" {
		t.Errorf("输入被清空：%q", h.app.URLDraft.Peek())
	}
	if len(h.app.Items) != 0 {
		t.Errorf("未开始的保存写了记录：%+v", h.app.Items)
	}
	h.app.Busy.Set(false)
	h.queue.drain()
	h.clickFrame(t, "保存")
	if len(h.app.Items) != 1 {
		t.Fatalf("恢复后没有保存：%+v", h.app.Items)
	}
}

func TestLateResultsIgnoredAfterClose(t *testing.T) {
	h := newHarness(t)
	live := true
	h.app.Live = func() bool { return live }
	h.app.Choose = func(domain.Type) (string, error) { return "", errors.New("已关闭") }
	live = false
	h.app.addLocal(domain.TypeFile)
	time.Sleep(50 * time.Millisecond)
	h.queue.drain()
	if h.app.Notice.Peek() != "" {
		t.Errorf("窗口关闭后仍发布了结果：%q", h.app.Notice.Peek())
	}
}

func TestCollectionManagementFromNavigation(t *testing.T) {
	h := newHarness(t)
	// Create a root through the dialog.
	if err := h.tester.Click("新建集合"); err != nil {
		t.Fatal(err)
	}
	h.tester.Frame()
	h.app.CollectionName.Set("根集合")
	h.clickFrame(t, "保存")
	if len(h.app.Collections) != 1 {
		t.Fatalf("根集合没有创建：%+v", h.app.Collections)
	}
	rootID := h.app.Collections[0].Collection.ID
	// Select it, then create a child through the "子集合" button.
	h.clickFrame(t, "根集合")
	if h.app.Query.CollectionID != rootID {
		t.Fatalf("集合未选中：%+v", h.app.Query)
	}
	waitIdle(t, h)
	h.chooseMenu(t, "集合操作", "新建子集合")
	if h.app.CollectionParent != rootID {
		t.Fatalf("子集合父级为 %q，预期 %q", h.app.CollectionParent, rootID)
	}
	h.app.CollectionName.Set("子集合甲")
	h.clickFrame(t, "保存")
	if len(h.app.Collections) != 1 || len(h.app.Collections[0].Children) != 1 {
		t.Fatalf("子集合没有创建：%+v", h.app.Collections)
	}
	// A save of a collection returns to the root scope; select the parent
	// again before asking to delete it.
	h.clickFrame(t, "根集合")
	waitIdle(t, h)

	// Deleting the parent is refused with the reason the user needs.
	if err := h.tester.Click("根集合"); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, h)
	h.chooseMenu(t, "集合操作", "删除集合")
	if !strings.Contains(h.app.Notice.Peek(), "子集合") {
		t.Errorf("删除父集合没有说明原因：%q", h.app.Notice.Peek())
	}
	if len(h.app.Collections) != 1 || len(h.app.Collections[0].Children) != 1 {
		t.Fatalf("父集合被删除：%+v", h.app.Collections)
	}

	// Renaming the root works.
	h.chooseMenu(t, "集合操作", "重命名集合")
	h.app.CollectionName.Set("改名的根")
	h.clickFrame(t, "保存")
	if len(h.app.Collections) != 1 || h.app.Collections[0].Collection.Name != "改名的根" {
		t.Fatalf("重命名没有生效：%+v", h.app.Collections)
	}
}

func TestDeleteTagFromNavigationKeepsResources(t *testing.T) {
	h := newHarness(t)
	path := h.writeFile(t, "带标签的资源.txt")
	h.app.Choose = func(domain.Type) (string, error) { return path, nil }
	h.addFromMenu(t, "文件…")
	ctx := context.Background()
	if _, _, err := h.app.Library.CreateTag(ctx, "待删"); err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	waitIdle(t, h)
	h.clickFrame(t, "#待删")
	if h.app.Query.TagID == "" {
		t.Fatalf("标签未选中：%+v", h.app.Query)
	}
	h.chooseMenu(t, "标签操作", "删除标签")
	if len(h.app.Tags) != 0 {
		t.Fatalf("标签没有删除：%+v", h.app.Tags)
	}
	if h.app.Query.TagID != "" || h.app.Query.CollectionID != "" || h.app.Query.Type != "" {
		t.Errorf("删除后仍停留在已删除标签的范围：%+v", h.app.Query)
	}
	if len(h.app.Items) != 1 {
		t.Errorf("删除标签影响了收藏：%+v", h.app.Items)
	}
}

func TestFailedDeleteKeepsNavigation(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	root, err := h.app.Library.CreateCollection(ctx, "", "有子的父")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.app.Library.CreateCollection(ctx, root.ID, "子"); err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	h.app.chooseCollection(root)
	waitIdle(t, h)
	if h.app.Query.CollectionID != root.ID {
		t.Fatalf("筛选未设置：%+v", h.app.Query)
	}
	h.chooseMenu(t, "集合操作", "删除集合")
	if h.app.Query.CollectionID != root.ID {
		t.Errorf("删除失败却切换了筛选：%+v", h.app.Query)
	}
	if !strings.Contains(h.app.Notice.Peek(), "子集合") {
		t.Errorf("删除失败没有说明原因：%q", h.app.Notice.Peek())
	}
}

func TestNestedCollectionAppearsOnceInNavigation(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	root, err := h.app.Library.CreateCollection(ctx, "", "唯一父集合")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.app.Library.CreateCollection(ctx, root.ID, "唯一子集合"); err != nil {
		t.Fatal(err)
	}
	h.app.setOpen(root.ID, true)
	h.app.Reload()
	waitIdle(t, h)
	counts := map[string]int{}
	for _, text := range h.tester.Texts() {
		counts[text]++
	}
	// The parent has a child, so it is a branch row; building a leaf row as
	// well would show the name twice and give the tree two entries for it.
	if counts["唯一父集合"] != 1 {
		t.Errorf("父集合在导航中出现 %d 次：%+v", counts["唯一父集合"], counts)
	}
	if counts["唯一子集合"] != 1 {
		t.Errorf("子集合在导航中出现 %d 次：%+v", counts["唯一子集合"], counts)
	}
}

func TestAssignTagsToResourceThroughDetail(t *testing.T) {
	h := newHarness(t)
	path := h.writeFile(t, "标签目标.txt")
	h.app.Choose = func(domain.Type) (string, error) { return path, nil }
	h.addFromMenu(t, "文件…")
	waitIdle(t, h)
	if err := h.tester.Click("分配标签…"); err != nil {
		t.Fatal(err)
	}
	h.tester.Frame()
	h.app.TagDraft.Set([]string{"重要", "待读"})
	h.clickFrame(t, "保存")
	if len(h.app.DetailTags) != 2 {
		t.Fatalf("标签没有分配：%+v", h.app.DetailTags)
	}
	// The navigation shows the new tags, and the detail clears them when the
	// field is emptied.
	if len(h.app.Tags) != 2 {
		t.Fatalf("导航标签数量 %d：%+v", len(h.app.Tags), h.app.Tags)
	}
	if err := h.tester.Click("分配标签…"); err != nil {
		t.Fatal(err)
	}
	h.tester.Frame()
	h.app.TagDraft.Set(nil)
	h.clickFrame(t, "保存")
	if len(h.app.DetailTags) != 0 {
		t.Fatalf("清空标签没有生效：%+v", h.app.DetailTags)
	}
}

func TestTagDialogPicksExistingTagsWithoutTyping(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	for _, name := range []string{"工作", "读书 笔记"} {
		if _, _, err := h.app.Library.CreateTag(ctx, name); err != nil {
			t.Fatal(err)
		}
	}
	path := h.writeFile(t, "快捷标签.txt")
	h.app.Choose = func(domain.Type) (string, error) { return path, nil }
	h.addFromMenu(t, "文件…")
	waitIdle(t, h)
	if err := h.tester.Click("分配标签…"); err != nil {
		t.Fatal(err)
	}
	h.tester.Frame()
	if !h.tester.HasText("已有标签") {
		t.Fatalf("对话框没有列出已有标签：%q", h.tester.Texts())
	}

	// One click adds an existing tag, and a second one takes it out again.
	if err := h.tester.Click("添加标签 工作"); err != nil {
		t.Fatal(err)
	}
	h.tester.Frame()
	if !slices.Equal(h.app.TagDraft.Peek(), []string{"工作"}) {
		t.Fatalf("点选后草稿为 %q", h.app.TagDraft.Peek())
	}
	if err := h.tester.Click("移除标签 工作"); err != nil {
		t.Fatal(err)
	}
	h.tester.Frame()
	if !slices.Equal(h.app.TagDraft.Peek(), []string{}) {
		t.Fatalf("再次点选后草稿为 %q", h.app.TagDraft.Peek())
	}

	// A tag whose name has a space stays one tag instead of being split.
	if err := h.tester.Click("添加标签 读书 笔记"); err != nil {
		t.Fatal(err)
	}
	h.tester.Frame()
	if !slices.Equal(h.app.TagDraft.Peek(), []string{"读书 笔记"}) {
		t.Fatalf("带空格的标签被拆开了：%q", h.app.TagDraft.Peek())
	}
	h.clickFrame(t, "保存")
	if len(h.app.DetailTags) != 1 || h.app.DetailTags[0].Name != "读书 笔记" {
		t.Fatalf("快捷选择没有保存：%+v", h.app.DetailTags)
	}
}

func TestTagDialogSuggestsExistingTagsAndKeepsTypedText(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	for _, name := range []string{"资料", "资料库"} {
		if _, _, err := h.app.Library.CreateTag(ctx, name); err != nil {
			t.Fatal(err)
		}
	}
	path := h.writeFile(t, "标签建议.txt")
	h.app.Choose = func(domain.Type) (string, error) { return path, nil }
	h.addFromMenu(t, "文件…")
	waitIdle(t, h)
	if err := h.tester.Click("分配标签…"); err != nil {
		t.Fatal(err)
	}
	h.tester.Frame()

	// Typing narrows the suggestions to the tags that exist, and the popup
	// is a list of options rather than the quick picks.
	if err := h.tester.Click("标签"); err != nil {
		t.Fatal(err)
	}
	h.tester.Type("资料库")
	if _, ok := findAccess(h.tester, goui.RoleListItem, "资料库"); !ok {
		t.Fatalf("输入没有给出标签建议：%v", h.tester.AccessAll())
	}
	if _, ok := findAccess(h.tester, goui.RoleListItem, "资料"); ok {
		t.Fatalf("建议没有按输入筛选：%v", h.tester.AccessAll())
	}
	h.tester.Key(0, goui.KeyDown)
	h.tester.Key(0, goui.KeyEnter)
	h.tester.Frame()
	if !slices.Equal(h.app.TagDraft.Peek(), []string{"资料库"}) {
		t.Fatalf("选择建议后草稿为 %q", h.app.TagDraft.Peek())
	}

	// A name typed but not yet turned into a tag is still saved, even while
	// the suggestion popup is open.
	h.tester.Type("资")
	h.tester.Frame()
	if h.app.TagQuery.Peek() != "资" {
		t.Fatalf("输入中的文本为 %q", h.app.TagQuery.Peek())
	}
	h.clickFrame(t, "保存")
	names := map[string]bool{}
	for _, tag := range h.app.DetailTags {
		names[tag.Name] = true
	}
	if !names["资料库"] || !names["资"] {
		t.Fatalf("保存结果 %+v", h.app.DetailTags)
	}
}

func TestTagSuggestionsPreferNamesStartingWithTheQuery(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	for _, name := range []string{"工作", "库房", "资料", "资料库"} {
		if _, _, err := h.app.Library.CreateTag(ctx, name); err != nil {
			t.Fatal(err)
		}
	}
	h.app.Reload()
	waitIdle(t, h)

	h.app.TagQuery.Set("库")
	if got, want := h.app.tagSuggestions(), []string{"库房", "资料库"}; !slices.Equal(got, want) {
		t.Errorf("前缀匹配应排在包含匹配前：%q", got)
	}
	h.app.TagQuery.Set("资料库")
	if got, want := h.app.tagSuggestions(), []string{"资料库"}; !slices.Equal(got, want) {
		t.Errorf("完整名称只应匹配自身：%q", got)
	}
	h.app.TagQuery.Set("")
	if got := h.app.tagSuggestions(); len(got) != 4 {
		t.Errorf("空输入应给出全部标签：%q", got)
	}
}

func TestMoveCollectionThroughNavigation(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	a, err := h.app.Library.CreateCollection(ctx, "", "甲")
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.app.Library.CreateCollection(ctx, "", "乙")
	if err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	h.app.chooseCollection(a)
	waitIdle(t, h)

	h.chooseMenu(t, "集合操作", "移动集合")
	// The dialog must not offer the collection itself as a target.
	for _, candidate := range h.app.moveCandidates() {
		if candidate.ID == a.ID {
			t.Errorf("移动对话框提供了自身作为目标")
		}
		if candidate.ID == b.ID {
			return // 乙 is offered, which is what the test needs
		}
	}
	t.Fatal("移动对话框没有提供合法目标")
}

func TestMoveCollectionMakesItAChild(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	a, err := h.app.Library.CreateCollection(ctx, "", "甲")
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.app.Library.CreateCollection(ctx, "", "乙")
	if err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	h.app.chooseCollection(a)
	waitIdle(t, h)
	h.chooseMenu(t, "集合操作", "移动集合")
	h.clickFrame(t, "乙")
	waitIdle(t, h)
	h.app.Reload()
	waitIdle(t, h)
	var found bool
	for _, root := range h.app.Collections {
		if root.Collection.ID == b.ID {
			for _, child := range root.Children {
				if child.Collection.ID == a.ID {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatalf("移动没有生效：%+v", h.app.Collections)
	}
}

// TestWindowFollowsSignalsWithoutAPublish is the heart of the MyGo 1.0 model:
// a signal written by a handler repaints what reads it, on the next frame,
// with no publish of the plain model. It guards the one failure the compiler
// cannot catch, a binding reduced to a single read, which would leave that
// part of the window frozen while every test that clicks and then reads the
// model still passed.
func TestWindowFollowsSignalsWithoutAPublish(t *testing.T) {
	h := newHarness(t)
	id := h.addNamedFile(t, "跟随.txt")
	h.app.Reload()
	waitIdle(t, h)
	// The inspector is contextual, so a record has to be chosen before it
	// exists at all.
	h.app.selectResource(id)
	waitIdle(t, h)
	if h.app.Detail == nil {
		t.Fatalf("详情没有跟随选中：%+v", h.app.Detail)
	}
	// A publish makes the frames drain; the writes below go straight to the
	// signals, as a handler's do, and only a frame follows them.
	before := h.tester.Stats()

	// The inspector follows its own signal, not Rev.
	if !h.app.InspectorOpen.Peek() {
		t.Fatal("检查器默认应展开")
	}
	h.app.toggleInspector()
	h.tester.Frame()
	if h.tester.HasText("不属于任何集合") {
		t.Errorf("折叠后检查器仍在绘制：%q", h.tester.Texts())
	}
	if _, ok := h.tester.Find("显示详情"); !ok {
		t.Errorf("折叠后没有重新打开的入口：%q", h.tester.Texts())
	}
	h.app.toggleInspector()
	h.tester.Frame()
	if !h.tester.HasText("不属于任何集合") {
		t.Errorf("展开后检查器没有回来：%q", h.tester.Texts())
	}

	// The view toggle follows ViewMode, and the grid shows its own cards.
	h.app.ViewMode.Set(ViewModeGrid)
	h.tester.Frame()
	if _, ok := h.tester.Find("资源网格"); !ok {
		t.Errorf("切到网格后没有网格：%q", h.tester.Texts())
	}
	h.app.ViewMode.Set(ViewModeList)
	h.tester.Frame()
	if _, ok := h.tester.Find("资源列表"); !ok {
		t.Errorf("切回列表后没有列表：%q", h.tester.Texts())
	}

	// A search's outcome follows its signals.
	h.app.SearchError.Set("搜索失败：演示")
	h.tester.Frame()
	if !h.tester.HasText("搜索失败：演示") {
		t.Errorf("搜索失败没有显示：%q", h.tester.Texts())
	}
	if h.tester.Stats().Frames == before.Frames {
		t.Error("写入信号后没有任何一帧重绘")
	}
}
