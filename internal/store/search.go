package store

import (
	"strings"

	"github.com/wyl001/larder/internal/domain"
)

// SearchResources reads one page of the library matching a query. Every
// condition narrows the same result: the keyword is a literal substring of
// the stored search text, the type, collection and tag conditions must all
// hold, and a collection matches only its direct members. Resources are
// returned newest first, at most query.PageSize()+1 of them so the caller can
// tell whether another page exists.
//
// The keyword is compared with LIKE, which SQLite folds case-insensitively
// for ASCII only; the service lowercases both the stored text and the
// keyword, so the comparison keeps working for every other script. LIKE's
// wildcards are escaped at this boundary: the keyword is a literal substring,
// never a pattern.
func (s *Session) SearchResources(query domain.Query) ([]domain.Resource, bool, error) {
	sql := resourceColumns
	args := make([]any, 0, 5)
	conditions := make([]string, 0, 5)

	// Placeholders are the bare '?', which SQLite numbers in the order they
	// appear, so args are appended in the same order as the conditions and no
	// counter has to be turned into a number.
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
	if after := query.After; after != nil {
		// The sort key is (created_at DESC, id DESC), so the rows after the
		// cursor are those strictly older, or at the same time with a smaller
		// identifier. A row written meanwhile sorts before the cursor and is
		// therefore not repeated in this page.
		if after.CreatedAt == 0 || after.ID == "" {
			return nil, false, domain.ErrInvalidQuery
		}
		conditions = append(conditions, `(created_at < ? OR (created_at = ? AND id < ?))`)
		// The timestamp appears twice in the condition, so it is bound twice:
		// bare placeholders have no numbers to share.
		args = append(args, after.CreatedAt, after.CreatedAt, after.ID)
	}
	if len(conditions) > 0 {
		sql += " WHERE " + strings.Join(conditions, " AND ")
	}
	sql += ` ORDER BY created_at DESC, id DESC LIMIT ?`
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
