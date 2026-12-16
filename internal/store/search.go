package store

import (
	"strings"

	"github.com/wyl001/larder/internal/domain"
)

// SearchResources reads one page of the library matching a query. Every
// condition narrows the same result: the keyword is a literal substring of
// the stored search text, the type, collection, tag and scope conditions must
// all hold, and a collection matches only its direct members. The order is the
// query's sort, at most query.PageSize()+1 rows, so the caller can tell
// whether another page exists.
//
// A record in the recycle bin is visible only through ScopeTrash. The scope,
// filters and sort all apply to the same SQL statement, and the cursor carries
// the sort key of the row it follows, so combining them never repeats or skips
// a row.
//
// The keyword is compared with LIKE, which SQLite folds case-insensitively
// for ASCII only; the service lowercases both the stored text and the
// keyword, so the comparison keeps working for every other script. LIKE's
// wildcards are escaped at this boundary: the keyword is a literal substring,
// never a pattern.
func (s *Session) SearchResources(query domain.Query) ([]domain.Resource, bool, error) {
	sql := resourceColumns
	args := make([]any, 0, 8)
	conditions := make([]string, 0, 8)

	// Placeholders are the bare '?', which SQLite numbers in the order they
	// appear, so args are appended in the same order as the conditions and no
	// counter has to be turned into a number.
	if query.Scope == domain.ScopeTrash {
		conditions = append(conditions, `deleted_at IS NOT NULL`)
	} else {
		conditions = append(conditions, `deleted_at IS NULL`)
	}

	keyword := query.Keyword
	if keyword != "" {
		// The stored text is already folded, so only the pattern's own
		// characters need escaping. '!' is the escape character: it appears
		// rarely in a name and keeps the SQL readable; escapeLike escapes it
		// along with % and _ so a keyword containing it stays literal too.
		conditions = append(conditions, `search_text LIKE ? ESCAPE '!'`)
		args = append(args, "%"+escapeLike(keyword)+"%")
	}
	if query.Type != "" {
		conditions = append(conditions, `type = ?`)
		args = append(args, string(query.Type))
	}
	if query.CollectionID != "" {
		conditions = append(conditions, `EXISTS (SELECT 1 FROM resource_collections rc
			WHERE rc.resource_id = resources.id AND rc.collection_id = ?)`)
		args = append(args, query.CollectionID)
	}
	if query.TagID != "" {
		conditions = append(conditions, `EXISTS (SELECT 1 FROM resource_tags rt
			WHERE rt.resource_id = resources.id AND rt.tag_id = ?)`)
		args = append(args, query.TagID)
	}
	switch query.Scope {
	case domain.ScopeRecentOpened:
		conditions = append(conditions, `last_opened_at IS NOT NULL`)
	case domain.ScopeRecentAdded:
		if query.Since > 0 {
			conditions = append(conditions, `created_at >= ?`)
			args = append(args, query.Since)
		}
	case domain.ScopeMissing:
		conditions = append(conditions, `status = 'MISSING'`)
	}
	if after := query.After; after != nil {
		condition, cursorArgs, err := cursorCondition(query.Sort, after)
		if err != nil {
			return nil, false, err
		}
		conditions = append(conditions, condition)
		args = append(args, cursorArgs...)
	}
	if len(conditions) > 0 {
		sql += " WHERE " + strings.Join(conditions, " AND ")
	}
	sql += orderBy(query.Sort) + ` LIMIT ?`
	args = append(args, int64(query.PageSize()+1))

	rows, err := s.Query(sql, args...)
	if err != nil {
		return nil, false, err
	}
	list := make([]domain.Resource, 0, len(rows.Values))
	for _, values := range rows.Values {
		resource, err := decodeResource(values)
		if err != nil {
			return nil, false, err
		}
		list = append(list, resource)
	}
	more := len(list) > query.PageSize()
	if more {
		list = list[:query.PageSize()]
	}
	return list, more, nil
}

// orderBy is the statement's sort. Every order ends with the same
// (created_at DESC, id DESC) tie-break, which is what makes the cursor exact:
// two rows with the same name or the same opened time still have one defined
// position.
func orderBy(sort domain.Sort) string {
	switch sort {
	case domain.SortOpened:
		return ` ORDER BY (last_opened_at IS NULL) ASC, last_opened_at DESC, created_at DESC, id DESC`
	case domain.SortName:
		return ` ORDER BY name COLLATE NOCASE ASC, created_at DESC, id DESC`
	default:
		return ` ORDER BY created_at DESC, id DESC`
	}
}

// cursorCondition is the rows strictly after the cursor in the query's order.
// The cursor validates against the sort it was made for, so a cursor from one
// order cannot silently continue another.
func cursorCondition(sort domain.Sort, after *domain.Cursor) (string, []any, error) {
	if after == nil || after.CreatedAt == 0 || after.ID == "" {
		return "", nil, domain.ErrInvalidQuery
	}
	switch sort {
	case domain.SortOpened:
		if after.OpenedAt == nil {
			// The cursor row has never been opened; those sort last, so the
			// next page is the older never-opened rows only.
			return `(last_opened_at IS NULL AND (created_at < ? OR (created_at = ? AND id < ?)))`,
				[]any{after.CreatedAt, after.CreatedAt, after.ID}, nil
		}
		return `((last_opened_at IS NOT NULL AND (last_opened_at < ? OR (last_opened_at = ? AND (created_at < ? OR (created_at = ? AND id < ?))))) OR last_opened_at IS NULL)`,
			[]any{*after.OpenedAt, *after.OpenedAt, after.CreatedAt, after.CreatedAt, after.ID}, nil
	case domain.SortName:
		if after.Name == "" {
			return "", nil, domain.ErrInvalidQuery
		}
		return `(name COLLATE NOCASE > ? COLLATE NOCASE OR (name COLLATE NOCASE = ? COLLATE NOCASE AND (created_at < ? OR (created_at = ? AND id < ?))))`,
			[]any{after.Name, after.Name, after.CreatedAt, after.CreatedAt, after.ID}, nil
	default:
		// The sort key is (created_at DESC, id DESC), so the rows after the
		// cursor are those strictly older, or at the same time with a smaller
		// identifier. A row written meanwhile sorts before the cursor and is
		// therefore not repeated in this page.
		return `(created_at < ? OR (created_at = ? AND id < ?))`,
			[]any{after.CreatedAt, after.CreatedAt, after.ID}, nil
	}
}

// escapeLike makes a keyword a literal with LIKE's own escape character.
func escapeLike(text string) string {
	if !strings.ContainsAny(text, "!%_") {
		return text
	}
	var out strings.Builder
	out.Grow(len(text) + 4)
	for _, r := range text {
		switch r {
		case '!', '%', '_':
			out.WriteByte('!')
		}
		out.WriteRune(r)
	}
	return out.String()
}
