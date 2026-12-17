package ui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/service"
	"github.com/wyl001/larder/internal/store"

	gostyle "github.com/egoist/mygo/style"
	goui "github.com/egoist/mygo/ui"
)

// TestSearchFieldReservesSpaceForIconAndClearButton guards the padding that
// keeps the placeholder clear of the magnifier and typed text clear of the
// clear button.
func TestSearchFieldReservesSpaceForIconAndClearButton(t *testing.T) {
	pad := gostyle.Resolve(searchFieldStyle).Padding()
	// The magnifier sits at Left(8) and is 14 wide; the clear button sits at
	// Right(6) and is 16 wide.
	if pad.Left < 28 {
		t.Errorf("搜索框左内边距为 %.0f，小于图标与文字所需 28，占位文字会与放大镜重叠", pad.Left)
	}
	if pad.Right < 26 {
		t.Errorf("搜索框右内边距为 %.0f，小于清除按钮所需 26，输入文字会与清除按钮重叠", pad.Right)
	}
}

// hasTextContaining reports whether any text node contains want.
func hasTextContaining(texts []string, want string) bool {
	for _, text := range texts {
		if strings.Contains(text, want) {
			return true
		}
	}
	return false
}

// addNamedFile saves a file with the given name through the window's service
// and returns the saved record's identifier.
func (h *harness) addNamedFile(t *testing.T, name string) string {
	t.Helper()
	path := h.writeFile(t, name)
	result, err := h.app.Library.Save(context.Background(), service.Draft{Type: domain.TypeFile, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	return result.Resource.ID
}

func TestSearchNarrowsListAndEmptyState(t *testing.T) {
	h := newHarness(t)
	h.addNamedFile(t, "会议记录 甲.txt")
	h.addNamedFile(t, "购物清单 乙.txt")
	h.app.Reload()
	waitIdle(t, h)

	h.typeSearch(t, "会议")
	if len(h.app.Items) != 1 || h.app.Items[0].Name != "会议记录 甲.txt" {
		t.Fatalf("搜索列表不正确：%+v", h.app.Items)
	}
	if h.app.Query.Keyword != "会议" {
		t.Errorf("查询没有应用关键词：%+v", h.app.Query)
	}
	if !hasTextContaining(h.tester.Texts(), "搜索「会议」") {
		t.Errorf("结果摘要没有说明关键词：%q", h.tester.Texts())
	}

	// No match shows a state that is distinguishable from an empty library.
	h.typeSearch(t, "不存在的词")
	if len(h.app.Items) != 0 {
		t.Fatalf("未命中仍有记录：%+v", h.app.Items)
	}
	if !h.tester.HasText("没有找到匹配的资源") {
		t.Errorf("未命中状态不正确：%q", h.tester.Texts())
	}

	// Clearing the filters returns the whole library.
	h.clickFrame(t, "清除筛选")
	if len(h.app.Items) != 2 || h.app.Keyword.Peek() != "" || h.app.Query.Keyword != "" {
		t.Fatalf("清除筛选后列表不正确：%+v", h.app.Items)
	}
}

func TestSearchKeywordCombinesWithNavigationFilter(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	collection, err := h.app.Library.CreateCollection(ctx, "", "资料")
	if err != nil {
		t.Fatal(err)
	}
	inside := h.addNamedFile(t, "会议 在内.txt")
	outside := h.addNamedFile(t, "会议 在外.txt")
	if err := h.app.Library.SetResourceCollections(ctx, inside, []string{collection.ID}); err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	waitIdle(t, h)

	// Choosing a collection narrows the list and leaves the keyword alone.
	h.typeSearch(t, "会议")
	h.clickFrame(t, "资料")
	if h.app.Query.CollectionID != collection.ID {
		t.Fatalf("集合筛选未设置：%+v", h.app.Query)
	}
	if len(h.app.Items) != 1 || h.app.Items[0].ID != inside {
		t.Fatalf("关键词加集合的结果不正确：%+v", h.app.Items)
	}
	if h.app.Keyword.Peek() != "会议" {
		t.Errorf("切换集合清掉了关键词：%q", h.app.Keyword.Peek())
	}
	_ = outside
}

func TestSearchWaitsForTheTypingPause(t *testing.T) {
	h := newHarness(t)
	h.addNamedFile(t, "停顿测试.txt")
	h.app.Reload()
	waitIdle(t, h)
	// Type one character and look at the window before the pause is over: no
	// query may have started, or every keystroke would read the library.
	h.app.Keyword.Set("停")
	h.tester.Frame()
	h.queue.drain()
	if h.app.Searching.Peek() {
		t.Fatal("停顿结束前就开始了查询")
	}
	if h.app.Query.Keyword != "" {
		t.Errorf("停顿结束前就应用了关键词：%q", h.app.Query.Keyword)
	}
	// Half the pause later it still has not started; a second frame must not
	// start two queries either.
	h.tester.Advance(queryPause / 2)
	h.queue.drain()
	if h.app.Searching.Peek() {
		t.Fatalf("停顿未满 %v 就开始了查询", queryPause)
	}
	h.tester.Advance(queryPause)
	waitIdle(t, h)
	if h.app.Query.Keyword != "停" {
		t.Fatalf("停顿结束后没有查询：%q", h.app.Query.Keyword)
	}
	if len(h.app.Items) != 1 {
		t.Fatalf("结果不正确：%+v", h.app.Items)
	}
}

func TestSearchTypingPauseIgnoresResultOfOlderKeyword(t *testing.T) {
	h := newHarness(t)
	h.addNamedFile(t, "甲乙.txt")
	h.app.Reload()
	waitIdle(t, h)

	// Hold the store so the first query cannot finish until the second one
	// has been asked for; the first result must then be discarded.
	release := make(chan struct{})
	started := make(chan struct{})
	go func() {
		_ = h.db.Access(context.Background(), func(*store.Session) error {
			close(started)
			<-release
			return nil
		})
	}()
	<-started

	h.app.Keyword.Set("甲")
	h.app.startSearch()
	h.app.Keyword.Set("不存在的词")
	h.app.startSearch()
	close(release)

	waitIdle(t, h)
	if h.app.Searching.Peek() {
		t.Fatal("搜索没有结束")
	}
	if h.app.Query.Keyword != "不存在的词" {
		t.Fatalf("查询保留了旧关键词：%+v", h.app.Query)
	}
	// The older keyword matches one record; the newer one matches none, so a
	// late result would show the row again.
	if len(h.app.Items) != 0 {
		t.Fatalf("旧关键词的结果覆盖了新查询：%+v", h.app.Items)
	}
	if h.app.SearchError.Peek() != "" {
		t.Errorf("取消旧查询被当成失败：%q", h.app.SearchError.Peek())
	}
}

func TestSearchLoadMoreAppendsWithoutDuplicates(t *testing.T) {
	h := newHarness(t)
	for i := range 120 {
		h.addNamedFile(t, "批量"+string(rune('0'+i%10))+string(rune('a'+i/10))+".txt")
	}
	h.app.Reload()
	waitIdle(t, h)
	if len(h.app.Items) != domain.DefaultPageSize {
		t.Fatalf("首屏 %d 条，预期 %d", len(h.app.Items), domain.DefaultPageSize)
	}
	if !h.app.More || h.app.Next == nil {
		t.Fatal("首屏没有报告还有更多")
	}
	seen := map[string]bool{}
	for _, item := range h.app.Items {
		seen[item.ID] = true
	}
	before := len(h.app.Items)
	h.clickFrame(t, "加载更多")
	if len(h.app.Items) != 120 {
		t.Fatalf("加载更多后有 %d 条，预期 120", len(h.app.Items))
	}
	for _, item := range h.app.Items[before:] {
		if seen[item.ID] {
			t.Errorf("加载更多追加了已有的记录 %s", item.ID)
		}
		seen[item.ID] = true
	}
	if len(seen) != 120 {
		t.Errorf("加载更多后共 %d 条唯一记录，预期 120", len(seen))
	}
	if h.app.More || h.app.Next != nil {
		t.Errorf("最后一页仍报告还有更多：%v", h.app.More)
	}
}

func TestSearchFailureKeepsShownRows(t *testing.T) {
	h := newHarness(t)
	h.addNamedFile(t, "保留.txt")
	h.app.Reload()
	waitIdle(t, h)
	if err := h.db.Close(); err != nil {
		t.Fatal(err)
	}
	h.typeSearch(t, "保留")
	if h.app.SearchError.Peek() == "" {
		t.Fatalf("搜索失败没有提示：%+v", h.app)
	}
	if !strings.Contains(h.app.SearchError.Peek(), "搜索失败") {
		t.Errorf("失败提示不明确：%q", h.app.SearchError.Peek())
	}
	// The rows read before the failure stay on screen, and the stale cursor
	// of that page is not offered for a query that failed.
	if len(h.app.Items) != 1 || h.app.Items[0].Name != "保留.txt" {
		t.Errorf("失败后清空了已显示的结果：%+v", h.app.Items)
	}
	if h.app.Next != nil || h.app.More {
		t.Errorf("失败后仍保留了旧游标：next=%v more=%v", h.app.Next, h.app.More)
	}
}

func TestSearchResultsNotPublishedAfterClose(t *testing.T) {
	h := newHarness(t)
	h.addNamedFile(t, "迟到.txt")
	h.app.Reload()
	waitIdle(t, h)
	live := false
	h.app.Live = func() bool { return live }
	h.app.Keyword.Set("不存在的词")
	h.app.startSearch()
	time.Sleep(30 * time.Millisecond)
	h.queue.drain()
	// The query was applied on the main thread, but its page must not be
	// published once the window is gone: the rows shown are still the ones
	// read for the previous query.
	if len(h.app.Items) != 1 || h.app.Items[0].Name != "迟到.txt" {
		t.Errorf("窗口关闭后仍发布了搜索结果：%+v", h.app.Items)
	}
}

func TestFilterSelectorsAndNavigationShareOneQuery(t *testing.T) {
	h := newHarness(t)
	h.addNamedFile(t, "文件样品.txt")
	h.app.Reload()
	waitIdle(t, h)

	// The type filter narrows the query without the navigation. The selector
	// binds the query's own field, so there is no separate string to drift.
	h.app.Query.Type = domain.TypeFile
	h.app.queryEdited()
	waitIdle(t, h)
	if h.app.Query.Type != domain.TypeFile || len(h.app.Items) != 1 {
		t.Fatalf("类型筛选没有生效：%+v，%+v", h.app.Query, h.app.Items)
	}

	// Typing then clearing the keyword keeps the filter, and clicking the
	// navigation's type item keeps the fields in step.
	h.typeSearch(t, "样品")
	if len(h.app.Items) != 1 {
		t.Fatalf("关键词加类型筛选结果不正确：%+v", h.app.Items)
	}
	h.clickFrame(t, "文件")
	if h.app.Query.Type != domain.TypeFile || h.app.Keyword.Peek() != "样品" {
		t.Fatalf("导航没有保留关键词或类型：%+v", h.app.Query)
	}

}

func TestFilterSelectChangesTheQueryThroughTheControl(t *testing.T) {
	h := newHarness(t)
	h.addNamedFile(t, "选择器样品.txt")
	h.app.Reload()
	waitIdle(t, h)
	// The select is a real control: open it and choose an option, so the test
	// covers the path the user takes rather than calling the handler.
	h.chooseFilter(t, "类型筛选", "文件")
	if h.app.Query.Type != domain.TypeFile {
		t.Fatalf("选择器没有写入查询：%+v", h.app.Query)
	}
	if len(h.app.Items) != 1 {
		t.Fatalf("筛选结果不正确：%+v", h.app.Items)
	}
	// Choosing the neutral entry clears that dimension again.
	h.chooseFilter(t, "类型筛选", filterAll)
	if h.app.Query.Type != "" {
		t.Fatalf("选择「全部」没有清除类型：%+v", h.app.Query)
	}
}

// TestFilterSelectActuallyNarrowsTheList guards a defect that a query-state
// assertion alone would not catch: the popup wrote the chosen identifier while
// the change notice was read before the popup was built, so the query started
// from the previous choice. The window then showed the new choice beside a
// list the old choice had produced.
func TestFilterSelectActuallyNarrowsTheList(t *testing.T) {
	h := newHarness(t)
	image := h.writeFile(t, "海报.png")
	file := h.writeFile(t, "说明.txt")
	if _, err := h.app.Library.Save(context.Background(), service.Draft{Type: domain.TypeImage, Path: image}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.app.Library.Save(context.Background(), service.Draft{Type: domain.TypeFile, Path: file}); err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	waitIdle(t, h)
	if len(h.app.Items) != 2 {
		t.Fatalf("准备数据失败：%+v", h.app.Items)
	}

	h.chooseFilter(t, "类型筛选", "图片")
	// Both the query and the rows must agree on the new choice.
	if h.app.Query.Type != domain.TypeImage {
		t.Fatalf("查询没有采用新的类型：%+v", h.app.Query)
	}
	if len(h.app.Items) != 1 || h.app.Items[0].Name != "海报.png" {
		t.Fatalf("列表仍显示旧类型的结果：%+v", h.app.Items)
	}
	// A value the filter reports must be the one the rows were read for.
	if value, ok := h.tester.AccessByRole(goui.RolePopUpButton, "类型筛选"); ok && value.Value != domain.TypeImage.String() {
		t.Errorf("选择器读作 %q，列表却按 %q 过滤", value.Value, h.app.Query.Type)
	}
}

func TestRenamingChosenTagKeepsTheFilter(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	path := h.writeFile(t, "带标签.txt")
	saved, err := h.app.Library.Save(ctx, service.Draft{Type: domain.TypeFile, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.app.Library.SetResourceTags(ctx, saved.Resource.ID, []string{"旧标签"}); err != nil {
		t.Fatal(err)
	}
	h.app.Reload()
	waitIdle(t, h)
	h.clickFrame(t, "#旧标签")
	if h.app.Query.TagID == "" {
		t.Fatalf("标签筛选没有生效：%+v", h.app.Query)
	}
	// The rename dialog must start from the tag's name, not from a collection
	// lookup that knows nothing about tags.
	h.chooseMenu(t, "标签操作", "重命名标签")
	if h.app.TagName.Peek() != "旧标签" {
		t.Fatalf("重命名对话框的初始名称为 %q", h.app.TagName.Peek())
	}
	h.app.TagName.Set("新标签")
	h.clickFrame(t, "保存")
	if h.app.Query.TagID == "" || h.app.Query.TagID != tagIDOf(h, "新标签") {
		t.Fatalf("改名后筛选指向了别处：%+v", h.app.Query)
	}
	if len(h.app.Items) != 1 {
		t.Fatalf("改名后结果不正确：%+v", h.app.Items)
	}
}

// tagIDOf finds a tag's identifier by its name.
func tagIDOf(h *harness, name string) string {
	for _, tag := range h.app.Tags {
		if tag.Name == name {
			return tag.ID
		}
	}
	return ""
}

func TestLateDetailDoesNotOverrideNewerSelection(t *testing.T) {
	h := newHarness(t)
	first := h.addNamedFile(t, "先看.txt")
	second := h.addNamedFile(t, "后看.txt")
	h.app.Reload()
	waitIdle(t, h)
	h.app.selectResource(first)
	waitIdle(t, h)

	// Hold the store so the detail read for the first record cannot finish
	// until the selection has moved to the second one.
	release := make(chan struct{})
	started := make(chan struct{})
	go func() {
		_ = h.db.Access(context.Background(), func(*store.Session) error {
			close(started)
			<-release
			return nil
		})
	}()
	<-started
	h.app.reloadDetail()
	h.app.selectResource(second)
	close(release)
	waitIdle(t, h)

	if h.app.Chosen.Peek() != second {
		t.Fatalf("选中记录为 %q，预期 %q", h.app.Chosen.Peek(), second)
	}
	if h.app.Detail == nil || h.app.Detail.ID != second {
		t.Fatalf("详情被旧请求覆盖：%+v", h.app.Detail)
	}
}

func TestSearchSelectionFollowsRecordAcrossFilters(t *testing.T) {
	h := newHarness(t)
	kept := h.addNamedFile(t, "保留记录.txt")
	h.addNamedFile(t, "其他记录.txt")
	h.app.Reload()
	waitIdle(t, h)
	h.app.selectResource(kept)
	waitIdle(t, h)
	if h.app.Detail == nil || h.app.Detail.ID != kept {
		t.Fatalf("详情没有跟随选中：%+v", h.app.Detail)
	}
	// A search that excludes the chosen record clears the selection instead
	// of pointing the detail at another row.
	h.typeSearch(t, "其他")
	if h.app.Chosen.Peek() != "" || h.app.Detail != nil {
		t.Fatalf("筛选后仍保留范围外的选中：%q %+v", h.app.Chosen.Peek(), h.app.Detail)
	}
}

func TestNavigationKeepsThePageInsteadOfFlashingSkeletons(t *testing.T) {
	h := newHarness(t)
	h.addNamedFile(t, "报告.txt")
	h.app.Reload()
	waitIdle(t, h)

	// Narrow to a type with no rows, so the next switch starts from an empty
	// page: that is the case where every click used to show skeleton rows.
	h.app.chooseType(domain.TypeImage)
	waitIdle(t, h)
	if len(h.app.Items) != 0 {
		t.Fatalf("图片应无结果：%+v", h.app.Items)
	}

	// Switch again. The answer is still in flight because the harness holds
	// published results until waitIdle, so this frame is what the user sees
	// between the click and the answer.
	h.app.chooseType(domain.TypeVideo)
	h.tester.Frame()
	if !h.app.Searching.Peek() {
		t.Fatal("切换类型后应处于搜索中")
	}
	texts := h.tester.Texts()
	if hasTextContaining(texts, "正在搜索") {
		t.Errorf("快速查询不应显示搜索提示：%q", texts)
	}
	if !hasTextContaining(texts, "没有找到匹配的资源") {
		t.Errorf("查询进行中应保留上一页的空状态：%q", texts)
	}

	// A read slow enough to notice still says so: once the deadline passes,
	// the placeholder takes over.
	h.tester.Advance(searchPlaceholderDelay + 50*time.Millisecond)
	if !hasTextContaining(h.tester.Texts(), "正在搜索") {
		t.Errorf("慢查询应显示搜索提示：%q", h.tester.Texts())
	}

	waitIdle(t, h)
	if len(h.app.Items) != 0 {
		t.Fatalf("视频应无结果：%+v", h.app.Items)
	}
}

// TestKeywordSearchDoesNotRereadNavigation guards the search path's cost: a
// keyword narrows the list, and the global navigation counts cannot change
// with it, so the query must not carry four count reads and the collection
// tree. A row written behind the app's back is only visible through an
// explicit navigation read, which makes the difference observable.
func TestKeywordSearchDoesNotRereadNavigation(t *testing.T) {
	h := newHarness(t)
	h.addNamedFile(t, "导航缓存.txt")
	h.app.Reload()
	waitIdle(t, h)

	err := h.db.Access(context.Background(), func(session *store.Session) error {
		_, err := session.Execute("INSERT INTO tags (id, name) VALUES ('direct', '直插标签')")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	h.typeSearch(t, "导航")
	if len(h.app.Tags) != 0 {
		t.Fatalf("关键词搜索重读了导航：%+v", h.app.Tags)
	}

	h.app.Reload()
	waitIdle(t, h)
	if len(h.app.Tags) != 1 || h.app.Tags[0].Name != "直插标签" {
		t.Fatalf("重新加载没有读到导航：%+v", h.app.Tags)
	}
}
