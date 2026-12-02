package store

import (
	"errors"
	"fmt"

	"github.com/wyl001/larder/internal/domain"

	"github.com/egoist/mygo/plugins/sqlite"
)

// ListCollections returns every collection, parents included, so the
// service can build the tree without a query per node.
func (s *Session) ListCollections() ([]domain.Collection, error) {
	rows, err := s.Query(`SELECT id, name, COALESCE(parent_id, ''), created_at FROM collections ORDER BY name`)
	if err != nil {
		return nil, err
	}
	list := make([]domain.Collection, 0, len(rows.Values))
	for _, values := range rows.Values {
		if len(values) != 4 {
			return nil, fmt.Errorf("集合行有 %d 列，预期 4 列", len(values))
		}
		created, ok := values[3].(int64)
		if !ok {
			return nil, fmt.Errorf("集合创建时间不是整数：%T", values[3])
		}
		list = append(list, domain.Collection{
			ID:        asString(values[0]),
			Name:      asString(values[1]),
			ParentID:  asString(values[2]),
			CreatedAt: fromMillis(created),
		})
	}
	return list, nil
}

// InsertCollection adds a collection, reporting a duplicate identifier as a
// conflict.
func (s *Session) InsertCollection(c domain.Collection) error {
	_, err := s.Execute(`INSERT INTO collections (id, name, parent_id, created_at) VALUES (?1,?2,?3,?4)`,
		c.ID, c.Name, nullable(c.ParentID), nowMillis(c.CreatedAt))
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

// RenameCollection changes only the name.
func (s *Session) RenameCollection(id, name string) error {
	result, err := s.Execute(`UPDATE collections SET name = ?2 WHERE id = ?1`, id, name)
	if err != nil {
		return err
	}
	if result.Changes == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// MoveCollection sets the parent, or clears it when parentID is empty. The
// caller has already refused a cycle; the check constraint keeps a
// collection from being its own parent even if a caller skips that rule.
func (s *Session) MoveCollection(id, parentID string) error {
	result, err := s.Execute(`UPDATE collections SET parent_id = ?2 WHERE id = ?1`, id, nullable(parentID))
	if err != nil {
		if isCheckViolation(err) {
			return domain.ErrCycle
		}
		return err
	}
	if result.Changes == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// ancestors returns the chain from the given collection up to its root,
// walking parent_id in SQL so the service does not need a query per level.
// ancestorDepthLimit bounds the ancestor walk. A chain at the limit is
// reported as too deep rather than truncated: a truncated chain would make a
// cycle look absent and let a move create one.
const ancestorDepthLimit = 200

// ErrAncestryTooDeep reports a collection tree deeper than the walk allows.
var ErrAncestryTooDeep = errors.New("集合层级过深，无法安全移动")

func (s *Session) ancestors(id string) ([]string, error) {
	rows, err := s.Query(`WITH RECURSIVE chain(id, parent_id, depth) AS (
			SELECT id, parent_id, 0 FROM collections WHERE id = ?1
			UNION ALL
			SELECT c.id, c.parent_id, chain.depth + 1
			FROM collections c JOIN chain ON c.id = chain.parent_id
			WHERE chain.depth < ?2
		)
		SELECT id, depth FROM chain ORDER BY depth`, id, ancestorDepthLimit+1)
	if err != nil {
		return nil, err
	}
	chain := make([]string, 0, len(rows.Values))
	for _, values := range rows.Values {
		if len(values) != 2 {
			return nil, fmt.Errorf("祖先链返回 %d 列，预期 2 列", len(values))
		}
		depth, ok := values[1].(int64)
		if !ok {
			return nil, fmt.Errorf("祖先链深度不是整数：%T", values[1])
		}
		if depth > ancestorDepthLimit {
			return nil, ErrAncestryTooDeep
		}
		chain = append(chain, asString(values[0]))
	}
	return chain, nil
}

// Ancestors reports the chain from a collection up to its root, the
// collection itself first. It lets the service detect a cycle before moving.
func (s *Session) Ancestors(id string) ([]string, error) { return s.ancestors(id) }

// ChildCount counts a collection's direct children, which decides whether it
// may be deleted.
func (s *Session) ChildCount(id string) (int, error) {
	rows, err := s.Query(`SELECT count(*) FROM collections WHERE parent_id = ?1`, id)
	if err != nil {
		return 0, err
	}
	if len(rows.Values) != 1 || len(rows.Values[0]) != 1 {
		return 0, errors.New("子集合计数没有返回一行")
	}
	count, ok := rows.Values[0][0].(int64)
	if !ok {
		return 0, fmt.Errorf("子集合计数不是整数：%T", rows.Values[0][0])
	}
	return int(count), nil
}

// DeleteCollection removes the collection and its resource associations.
// The foreign key on resource_collections cascades only the associations, so
// resources and their tags survive; a child collection still referencing
// this one makes the database refuse the delete, and the caller reports that
// before calling, so this is a last-resort guard.
func (s *Session) DeleteCollection(id string) error {
	result, err := s.Execute(`DELETE FROM collections WHERE id = ?1`, id)
	if err != nil {
		if isForeignKeyViolation(err) {
			return domain.ErrHasChildren
		}
		return err
	}
	if result.Changes == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// SetResourceCollections replaces a resource's collection memberships in one
// transaction, so no query sees a half-updated set. It reports a conflict
// when a collection no longer exists.
func (s *Session) SetResourceCollections(resourceID string, collectionIDs []string) error {
	statements := []sqlite.Statement{{SQL: `DELETE FROM resource_collections WHERE resource_id = ?1`, Args: []any{resourceID}}}
	for _, id := range collectionIDs {
		statements = append(statements, sqlite.Statement{
			SQL:  `INSERT INTO resource_collections (resource_id, collection_id) VALUES (?1, ?2)`,
			Args: []any{resourceID, id},
		})
	}
	_, err := s.Transaction(statements)
	if err != nil {
		if isForeignKeyViolation(err) || isUniqueViolation(err) {
			return fmt.Errorf("%w：所选集合不存在或重复", domain.ErrConflict)
		}
		return err
	}
	return nil
}

// CollectionsOf lists the collections a resource belongs to.
func (s *Session) CollectionsOf(resourceID string) ([]domain.Collection, error) {
	rows, err := s.Query(`SELECT c.id, c.name, COALESCE(c.parent_id, ''), c.created_at
		FROM collections c JOIN resource_collections rc ON rc.collection_id = c.id
		WHERE rc.resource_id = ?1 ORDER BY c.name`, resourceID)
	if err != nil {
		return nil, err
	}
	list := make([]domain.Collection, 0, len(rows.Values))
	for _, values := range rows.Values {
		if len(values) != 4 {
			return nil, fmt.Errorf("集合行有 %d 列，预期 4 列", len(values))
		}
		created, ok := values[3].(int64)
		if !ok {
			return nil, fmt.Errorf("集合创建时间不是整数：%T", values[3])
		}
		list = append(list, domain.Collection{
			ID:        asString(values[0]),
			Name:      asString(values[1]),
			ParentID:  asString(values[2]),
			CreatedAt: fromMillis(created),
		})
	}
	return list, nil
}

// nullable turns an empty identifier into a NULL parent.
func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func asString(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}
