package domain

import (
	"errors"
	"time"
)

// Scope is a named view over the library that narrows a query without being
// one of its filters: the sidebar's common views and the recycle bin.
type Scope string

const (
	// ScopeAll is the whole library.
	ScopeAll Scope = ""
	// ScopeRecentOpened keeps the records the user has opened, newest first.
	ScopeRecentOpened Scope = "recent-opened"
	// ScopeRecentAdded keeps the records added within RecentWindow.
	ScopeRecentAdded Scope = "recent-added"
	// ScopeMissing keeps the local records whose last check found no path.
	ScopeMissing Scope = "missing"
	// ScopeTrash keeps the records in the recycle bin.
	ScopeTrash Scope = "trash"
)

// RecentWindow is how far back "最近收藏" looks.
const RecentWindow = 30 * 24 * time.Hour

// Sort is the order a page is read in. Every sort ends with the same
// (created_at DESC, id DESC) tie-break, so two rows with the same primary key
// can never swap between pages and a cursor always continues exactly where the
// previous page stopped.
type Sort string

const (
	// SortAdded is newest saved first, the library's natural order.
	SortAdded Sort = ""
	// SortOpened is most recently opened first; never-opened records follow.
	SortOpened Sort = "opened"
	// SortName is name A→Z, ignoring ASCII case; equal names fall back to
	// newest saved first.
	SortName Sort = "name"
)

// Query is what the list shows: a keyword, an optional type, collection and
// tag filter, a scope, an order and a position to continue from. An empty
// field adds no condition, and the conditions take the intersection of their
// results.
type Query struct {
	// Keyword is the text as the user typed it. Folding it is the service's
	// job; the store compares the folded form.
	Keyword string
	// Type, when not empty, keeps only that resource type.
	Type Type
	// CollectionID, when not empty, keeps only the direct members of that
	// collection: the parent/child relation organizes the tree, it does not
	// extend what a collection contains.
	CollectionID string
	// TagID, when not empty, keeps only the resources carrying that tag.
	TagID string
	// Scope, when not empty, keeps only that named view.
	Scope Scope
	// Sort is the order the page is read in.
	Sort Sort
	// Since is the lower bound of ScopeRecentAdded, in UTC milliseconds.
	// The service fills it from its own clock so a test can pin the window.
	Since int64
	// After is the last row of the previous page; a new query starts it at
	// nil. Paging by the row rather than by an offset keeps records from
	// appearing twice or being skipped when the library changes meanwhile.
	After *Cursor
	// Limit is the page size; 0 asks for the default page.
	Limit int
}

const (
	// DefaultPageSize is the first page the window reads. The page is bounded
	// so the list never reads a whole library at once; it is not a limit on how
	// many resources the user may keep.
	DefaultPageSize = 100
	// MaxPageSize bounds any caller's request, so a mistaken large limit
	// cannot make one query read the whole library.
	MaxPageSize = 500
)

// Cursor marks the end of a page: the row after which the next page starts.
// It carries the sort key of the sort that read the page, so a record inserted
// at the top meanwhile cannot shift the next page. CreatedAt and ID are always
// set as the final tie-break; OpenedAt and Name are used by their sorts.
type Cursor struct {
	CreatedAt int64 // UTC milliseconds, the stored value
	ID        string
	// OpenedAt is last_opened_at in UTC milliseconds for SortOpened; nil
	// when the row has never been opened (those sort last).
	OpenedAt *int64
	// Name is the stored name for SortName.
	Name string
}

// CursorOf returns the position after a resource for the default order.
func CursorOf(r Resource) Cursor {
	return Cursor{CreatedAt: r.CreatedAt.UTC().UnixMilli(), ID: r.ID}
}

// CursorFor returns the position after a resource in the given order.
func CursorFor(r Resource, sort Sort) Cursor {
	cursor := CursorOf(r)
	switch sort {
	case SortOpened:
		if r.OpenedAt != nil {
			opened := r.OpenedAt.UTC().UnixMilli()
			cursor.OpenedAt = &opened
		}
	case SortName:
		cursor.Name = r.Name
	}
	return cursor
}

// Page is one reading of a query.
type Page struct {
	Resources []Resource
	// More reports that the library has rows after this page, so the window
	// can offer to continue rather than guess from a full page.
	More bool
	// Next is where the following page starts; nil when More is false.
	Next *Cursor
}

// PageSize is the number of rows to read: the caller's request, or the
// default.
func (q Query) PageSize() int {
	switch {
	case q.Limit <= 0:
		return DefaultPageSize
	case q.Limit > MaxPageSize:
		return MaxPageSize
	}
	return q.Limit
}

// Errors a query reports.
var (
	// ErrInvalidQuery refuses a cursor that cannot be compared with the
	// stored timestamps, such as a zero time.
	ErrInvalidQuery = errors.New("查询条件无效")
)
