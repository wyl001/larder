package domain

import "errors"

// Query is what the list shows: a keyword, an optional type, collection and
// tag filter, and a position to continue from. An empty field adds no
// condition, and the conditions take the intersection of their results.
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
// It is the sort key of the last row shown, so a record inserted at the top
// meanwhile cannot shift the next page.
type Cursor struct {
	CreatedAt int64 // UTC milliseconds, the stored value
	ID        string
}

// CursorOf returns the position after a resource, for the next page.
func CursorOf(r Resource) Cursor {
	return Cursor{CreatedAt: r.CreatedAt.UTC().UnixMilli(), ID: r.ID}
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
