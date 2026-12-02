package service

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/store"

	"github.com/egoist/mygo/plugins/sqlite"
)

// treeOf returns the collection tree as nested id lists, so a test can say
// where a collection ended up without depending on display order.
func treeOf(t *testing.T, lib *Library) map[string][]string {
	t.Helper()
	roots, err := lib.Collections(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	var walk func(*CollectionNode)
	walk = func(n *CollectionNode) {
		children := make([]string, 0, len(n.Children))
		for _, child := range n.Children {
			children = append(children, child.Collection.Name)
			walk(child)
		}
		out[n.Collection.Name] = children
	}
	for _, root := range roots {
		walk(root)
	}
	return out
}

func TestCollectionTreeAndNesting(t *testing.T) {
	ctx := context.Background()
	lib, _ := newLibrary(t)
	root, err := lib.CreateCollection(ctx, "", "资料")
	if err != nil {
		t.Fatal(err)
	}
	child, err := lib.CreateCollection(ctx, root.ID, "文档")
	if err != nil {
		t.Fatal(err)
	}
	if child.ParentID != root.ID {
		t.Fatalf("子集合父级为 %q", child.ParentID)
	}
	if _, err := lib.CreateCollection(ctx, "missing", "孤儿"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("不存在的父集合：%v", err)
	}
	if _, err := lib.CreateCollection(ctx, "", "  "); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("空名称被接受：%v", err)
	}
	tree := treeOf(t, lib)
	if len(tree["资料"]) != 1 || tree["资料"][0] != "文档" {
		t.Errorf("树结构不正确：%+v", tree)
	}
	if _, ok := tree["孤儿"]; ok {
		t.Error("孤儿集合被创建")
	}
}

func TestMoveCollectionRefusesCycles(t *testing.T) {
	ctx := context.Background()
	lib, _ := newLibrary(t)
	root, err := lib.CreateCollection(ctx, "", "根")
	if err != nil {
		t.Fatal(err)
	}
	child, err := lib.CreateCollection(ctx, root.ID, "子")
	if err != nil {
		t.Fatal(err)
	}
	grandchild, err := lib.CreateCollection(ctx, child.ID, "孙")
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name string
		id   string
		into string
	}{
		{"移入自己", root.ID, root.ID},
		{"移入直接子集合", root.ID, child.ID},
		{"移入更深的后代", root.ID, grandchild.ID},
		{"移入孙集合", child.ID, grandchild.ID},
	} {
		if err := lib.MoveCollection(ctx, tc.id, tc.into); !errors.Is(err, domain.ErrCycle) {
			t.Errorf("%s：得到 %v，预期环错误", tc.name, err)
		}
	}
	// A valid move is accepted and the tree reflects it.
	sibling, err := lib.CreateCollection(ctx, root.ID, "兄弟")
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.MoveCollection(ctx, grandchild.ID, sibling.ID); err != nil {
		t.Fatalf("合法移动被拒绝：%v", err)
	}
	tree := treeOf(t, lib)
	if len(tree["兄弟"]) != 1 || tree["兄弟"][0] != "孙" {
		t.Errorf("移动后的树不正确：%+v", tree)
	}
	if len(tree["子"]) != 0 {
		t.Errorf("移动后原子集合仍有子集合：%+v", tree)
	}
	// Moving to the root is allowed.
	if err := lib.MoveCollection(ctx, sibling.ID, ""); err != nil {
		t.Fatalf("移到根被拒绝：%v", err)
	}
	if err := lib.MoveCollection(ctx, "missing", ""); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("移动不存在的集合：%v", err)
	}
}

func TestDeleteCollectionRefusesParentsAndKeepsResources(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	root, err := lib.CreateCollection(ctx, "", "父集合")
	if err != nil {
		t.Fatal(err)
	}
	child, err := lib.CreateCollection(ctx, root.ID, "子集合")
	if err != nil {
		t.Fatal(err)
	}
	path := draftFile(t, dir, "成员 文件.txt")
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path, Name: "成员"})
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.SetResourceCollections(ctx, saved.Resource.ID, []string{root.ID, child.ID}); err != nil {
		t.Fatal(err)
	}

	if err := lib.DeleteCollection(ctx, root.ID); !errors.Is(err, domain.ErrHasChildren) {
		t.Fatalf("删除有子集合的父集合：%v", err)
	}
	if err := lib.DeleteCollection(ctx, child.ID); err != nil {
		t.Fatalf("删除叶子集合失败：%v", err)
	}
	// The resource stays, with its remaining membership intact.
	saved2, err := lib.Get(ctx, saved.Resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved2.Name != "成员" {
		t.Errorf("删除集合影响了收藏：%+v", saved2)
	}
	collections, err := lib.CollectionsOf(ctx, saved.Resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(collections) != 1 || collections[0].ID != root.ID {
		t.Errorf("删除集合并未只清理该关联：%+v", collections)
	}
	if err := lib.DeleteCollection(ctx, child.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("重复删除集合：%v", err)
	}
}

func TestResourceBelongsToManyCollectionsAndStaysOneRecord(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	path := draftFile(t, dir, "多归属.txt")
	saved, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	first, err := lib.CreateCollection(ctx, "", "甲")
	if err != nil {
		t.Fatal(err)
	}
	second, err := lib.CreateCollection(ctx, "", "乙")
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.SetResourceCollections(ctx, saved.Resource.ID, []string{first.ID, second.ID, first.ID, ""}); err != nil {
		t.Fatal(err)
	}
	collections, err := lib.CollectionsOf(ctx, saved.Resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(collections) != 2 {
		t.Fatalf("关联数量 %d，预期 2（重复与空标识已去除）", len(collections))
	}
	// Both collection scopes list the same record, and neither lists the other.
	for _, collection := range []domain.Collection{first, second} {
		list, err := searchAll(ctx, lib, domain.Query{CollectionID: collection.ID})
		if err != nil {
			t.Fatal(err)
		}
		if len(list) != 1 || list[0].ID != saved.Resource.ID {
			t.Errorf("集合 %s 的资源列表不正确：%+v", collection.Name, list)
		}
	}
	list, err := searchAll(ctx, lib, domain.Query{CollectionID: "other"})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Errorf("不存在的集合返回了资源：%+v", list)
	}
	if err := lib.SetResourceCollections(ctx, "missing", []string{first.ID}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("为不存在的收藏分配集合：%v", err)
	}
	if err := lib.SetResourceCollections(ctx, saved.Resource.ID, []string{"gone"}); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("分配不存在的集合：%v", err)
	}
}

func TestCollectionScopeDoesNotIncludeChildMembers(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	parent, err := lib.CreateCollection(ctx, "", "父")
	if err != nil {
		t.Fatal(err)
	}
	child, err := lib.CreateCollection(ctx, parent.ID, "子")
	if err != nil {
		t.Fatal(err)
	}
	inChild, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: draftFile(t, dir, "子内.txt")})
	if err != nil {
		t.Fatal(err)
	}
	inParent, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: draftFile(t, dir, "父内.txt")})
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.SetResourceCollections(ctx, inChild.Resource.ID, []string{child.ID}); err != nil {
		t.Fatal(err)
	}
	if err := lib.SetResourceCollections(ctx, inParent.Resource.ID, []string{parent.ID}); err != nil {
		t.Fatal(err)
	}

	list, err := searchAll(ctx, lib, domain.Query{CollectionID: parent.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != inParent.Resource.ID {
		t.Errorf("父集合包含了子集合的成员：%+v", list)
	}
}

func TestScopeByTypeAndAll(t *testing.T) {
	ctx := context.Background()
	lib, dir := newLibrary(t)
	if _, err := lib.Save(ctx, Draft{Type: domain.TypeFile, Path: draftFile(t, dir, "a.txt")}); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Save(ctx, Draft{Type: domain.TypeURL, URL: "https://example.com/x"}); err != nil {
		t.Fatal(err)
	}
	files, err := searchAll(ctx, lib, domain.Query{Type: domain.TypeFile})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Type != domain.TypeFile {
		t.Errorf("类型范围不正确：%+v", files)
	}
	all, err := searchAll(ctx, lib, domain.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Errorf("全部资源返回 %d 条，预期 2", len(all))
	}
}

func TestCollectionCycleDetectionTerminatesOnForgedCycle(t *testing.T) {
	// A library restored from elsewhere could already contain a cycle. The
	// tree must still build, and the ancestor walk must terminate instead of
	// looping until the depth cap on every query.
	ctx := context.Background()
	lib, _ := newLibrary(t)
	if err := lib.database.Access(ctx, func(session *store.Session) error {
		for _, stmt := range []sqlite.Statement{
			{SQL: `INSERT INTO collections (id,name,created_at) VALUES ('x','X',1)`},
			{SQL: `INSERT INTO collections (id,name,parent_id,created_at) VALUES ('y','Y','x',1)`},
			{SQL: `UPDATE collections SET parent_id='y' WHERE id='x'`},
		} {
			if _, err := session.Transaction([]sqlite.Statement{stmt}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	roots, err := lib.Collections(ctx)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	visited := map[string]bool{}
	var visit func(nodes []*CollectionNode)
	visit = func(nodes []*CollectionNode) {
		for _, node := range nodes {
			if visited[node.Collection.ID] {
				t.Errorf("集合 %s 在树上出现了两次", node.Collection.ID)
				continue
			}
			visited[node.Collection.ID] = true
			seen++
			visit(node.Children)
		}
	}
	visit(roots)
	if seen != 2 {
		t.Errorf("成环数据中有 %d 个集合出现在树上，预期 2", seen)
	}
}

func TestTreeKeepsDeepChainsIntact(t *testing.T) {
	// A long chain must still nest after the cycle guard: the guard may only
	// refuse edges that would loop, never legitimate depth.
	ctx := context.Background()
	lib, _ := newLibrary(t)
	parent := ""
	for i := range 40 {
		created, err := lib.CreateCollection(ctx, parent, fmt.Sprintf("第 %d 层", i))
		if err != nil {
			t.Fatal(err)
		}
		parent = created.ID
	}
	roots, err := lib.Collections(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(roots) != 1 {
		t.Fatalf("根数量 %d，预期 1", len(roots))
	}
	depth := 0
	for node := roots[0]; node != nil; {
		depth++
		if len(node.Children) == 0 {
			break
		}
		node = node.Children[0]
	}
	if depth != 40 {
		t.Errorf("深度 %d，预期 40", depth)
	}
}

func TestDeepAncestryRefusesMoveInsteadOfMissingCycle(t *testing.T) {
	// A chain past the walk limit must refuse the move: a truncated chain
	// would make a cycle look absent and let the move create one.
	ctx := context.Background()
	lib, _ := newLibrary(t)
	var ids []string
	if err := lib.database.Access(ctx, func(session *store.Session) error {
		parent := ""
		for i := range 250 {
			id := fmt.Sprintf("chain-%03d", i)
			var parentArg any
			if parent != "" {
				parentArg = parent
			}
			if _, err := session.Execute(`INSERT INTO collections (id,name,parent_id,created_at) VALUES (?1,?2,?3,1)`, id, id, parentArg); err != nil {
				return err
			}
			ids = append(ids, id)
			parent = id
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	err := lib.MoveCollection(ctx, ids[0], ids[len(ids)-1])
	if !errors.Is(err, store.ErrAncestryTooDeep) {
		t.Fatalf("过深祖先链得到 %v，预期明确拒绝", err)
	}
}

// searchAll reads the first page of a query, the way the window does.
func searchAll(ctx context.Context, lib *Library, query domain.Query) ([]domain.Resource, error) {
	if query.Limit == 0 {
		query.Limit = 50
	}
	page, err := lib.Search(ctx, query)
	return page.Resources, err
}
