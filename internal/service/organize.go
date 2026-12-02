package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/store"
)

// CollectionNode is a collection with its children, for drawing the tree.
type CollectionNode struct {
	Collection domain.Collection
	Children   []*CollectionNode
}

// Collections returns the collection tree, roots first. Every collection is
// returned once; a collection whose parent is missing (which the foreign key
// prevents, but a restored older library could contain) is treated as a root
// rather than dropped, so nothing disappears from the navigation.
func (l *Library) Collections(ctx context.Context) ([]*CollectionNode, error) {
	var flat []domain.Collection
	if err := l.database.Access(ctx, func(session *store.Session) error {
		var err error
		flat, err = session.ListCollections()
		return err
	}); err != nil {
		return nil, err
	}
	return buildTree(flat), nil
}

func buildTree(flat []domain.Collection) []*CollectionNode {
	nodes := make(map[string]*CollectionNode, len(flat))
	for _, collection := range flat {
		nodes[collection.ID] = &CollectionNode{Collection: collection}
	}
	// Link each collection under its parent, unless that would close a cycle.
	// Walking up the parents of the prospective parent detects it: a chain
	// that reaches the collection itself means the edge would loop. Doing
	// this per edge, with every edge visited once, keeps the tree finite even
	// when the stored data already contains a cycle from a restored library.
	links := make(map[string]string, len(flat))
	for _, collection := range flat {
		if collection.ParentID == "" {
			continue
		}
		if _, ok := nodes[collection.ParentID]; !ok {
			continue
		}
		if reaches(collection.ParentID, collection.ID, nodes) {
			continue
		}
		links[collection.ID] = collection.ParentID
	}
	var roots []*CollectionNode
	for _, collection := range flat {
		node := nodes[collection.ID]
		parentID, hasParent := links[collection.ID]
		if !hasParent {
			roots = append(roots, node)
			continue
		}
		nodes[parentID].Children = append(nodes[parentID].Children, node)
	}
	return roots
}

// reaches reports whether walking up from start arrives at target, stopping
// after every collection has been seen once.
func reaches(start, target string, nodes map[string]*CollectionNode) bool {
	seen := map[string]bool{}
	for current := start; current != ""; {
		if current == target {
			return true
		}
		if seen[current] {
			return false
		}
		seen[current] = true
		parent, ok := nodes[current]
		if !ok {
			return false
		}
		current = parent.Collection.ParentID
	}
	return false
}

// CreateCollection adds a collection, under parentID when it is not empty.
func (l *Library) CreateCollection(ctx context.Context, parentID, name string) (domain.Collection, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return domain.Collection{}, fmt.Errorf("%w：集合名称不能为空", domain.ErrInvalid)
	}
	var created domain.Collection
	err := l.database.Access(ctx, func(session *store.Session) error {
		if parentID != "" {
			// The parent must exist; otherwise the insert would fail on a
			// foreign key with a message the user cannot act on.
			chain, err := session.Ancestors(parentID)
			if err != nil {
				return err
			}
			if len(chain) == 0 {
				return fmt.Errorf("%w：父集合不存在", domain.ErrNotFound)
			}
		}
		created = domain.Collection{ID: l.newID(), Name: name, ParentID: parentID, CreatedAt: l.now()}
		return session.InsertCollection(created)
	})
	return created, err
}

// RenameCollection changes a collection's name.
func (l *Library) RenameCollection(ctx context.Context, id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("%w：集合名称不能为空", domain.ErrInvalid)
	}
	return l.database.Access(ctx, func(session *store.Session) error {
		return session.RenameCollection(id, name)
	})
}

// MoveCollection reparents a collection. Moving it into itself or one of its
// descendants is refused: that would cut the moved part off the tree.
func (l *Library) MoveCollection(ctx context.Context, id, parentID string) error {
	if id == parentID {
		return domain.ErrCycle
	}
	return l.database.Access(ctx, func(session *store.Session) error {
		if parentID != "" {
			chain, err := session.Ancestors(parentID)
			if err != nil {
				return err
			}
			if len(chain) == 0 {
				return fmt.Errorf("%w：父集合不存在", domain.ErrNotFound)
			}
			for _, ancestor := range chain {
				if ancestor == id {
					return domain.ErrCycle
				}
			}
		}
		return session.MoveCollection(id, parentID)
	})
}

// DeleteCollection removes a collection and its memberships. A collection
// with children is refused with detail: the app never deletes the children
// recursively nor promotes them.
func (l *Library) DeleteCollection(ctx context.Context, id string) error {
	return l.database.Access(ctx, func(session *store.Session) error {
		count, err := session.ChildCount(id)
		if err != nil {
			return err
		}
		if count > 0 {
			return fmt.Errorf("%w（%d 个子集合）", domain.ErrHasChildren, count)
		}
		return session.DeleteCollection(id)
	})
}

// SetResourceCollections replaces which collections a resource belongs to.
// It does not touch the resource itself, so its identity, note and tags stay.
func (l *Library) SetResourceCollections(ctx context.Context, resourceID string, collectionIDs []string) error {
	return l.database.Access(ctx, func(session *store.Session) error {
		if _, err := session.Get(resourceID); err != nil {
			return err
		}
		return session.SetResourceCollections(resourceID, dedupe(collectionIDs))
	})
}

// AssignCollection adds one collection to a resource, keeping the others.
func (l *Library) AssignCollection(ctx context.Context, resourceID, collectionID string) error {
	return l.database.Access(ctx, func(session *store.Session) error {
		if _, err := session.Get(resourceID); err != nil {
			return err
		}
		current, err := session.CollectionsOf(resourceID)
		if err != nil {
			return err
		}
		ids := make([]string, 0, len(current)+1)
		for _, collection := range current {
			ids = append(ids, collection.ID)
		}
		ids = append(ids, collectionID)
		return session.SetResourceCollections(resourceID, dedupe(ids))
	})
}

// CollectionsOf lists a resource's collections.
func (l *Library) CollectionsOf(ctx context.Context, resourceID string) ([]domain.Collection, error) {
	var list []domain.Collection
	err := l.database.Access(ctx, func(session *store.Session) error {
		var err error
		list, err = session.CollectionsOf(resourceID)
		return err
	})
	return list, err
}

// dedupe keeps the first occurrence of each identifier, so a resource cannot
// carry the same association twice.
func dedupe(ids []string) []string {
	seen := make(map[string]bool, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}
