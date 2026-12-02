package domain

import (
	"errors"
	"time"
)

// Collection groups resources in a tree. Membership has no inheritance: a
// collection lists only the resources assigned to it, not those of its
// children.
type Collection struct {
	ID        string
	Name      string
	ParentID  string
	CreatedAt time.Time
}

// Tag labels a resource. Names are unique across the library.
type Tag struct {
	ID   string
	Name string
}

// Errors the collection and tag rules report.
var (
	// ErrCycle refuses moving a collection into itself or one of its
	// descendants, which would detach that part of the tree.
	ErrCycle = errors.New("不能把集合移动到自身或它的子集合中")
	// ErrHasChildren refuses deleting a collection that still has children:
	// the app never deletes them recursively nor promotes them silently.
	ErrHasChildren = errors.New("该集合还有子集合，请先移动或删除子集合")
)
