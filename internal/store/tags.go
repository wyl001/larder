package store

import (
	"fmt"

	"github.com/wyl001/larder/internal/domain"

	"github.com/egoist/mygo/plugins/sqlite"
)

// ListTags returns every tag, ordered by name.
func (s *Session) ListTags() ([]domain.Tag, error) {
	rows, err := s.Query(`SELECT id, name FROM tags ORDER BY name`)
	if err != nil {
		return nil, err
	}
	list := make([]domain.Tag, 0, len(rows.Values))
	for _, values := range rows.Values {
		if len(values) != 2 {
			return nil, fmt.Errorf("标签行有 %d 列，预期 2 列", len(values))
		}
		list = append(list, domain.Tag{ID: asString(values[0]), Name: asString(values[1])})
	}
	return list, nil
}

// FindTagByName returns the tag with this name, if the library has one.
func (s *Session) FindTagByName(name string) (domain.Tag, bool, error) {
	rows, err := s.Query(`SELECT id, name FROM tags WHERE name = ?1`, name)
	if err != nil {
		return domain.Tag{}, false, err
	}
	if len(rows.Values) == 0 {
		return domain.Tag{}, false, nil
	}
	return domain.Tag{ID: asString(rows.Values[0][0]), Name: asString(rows.Values[0][1])}, true, nil
}

// InsertTag adds a tag; a duplicate name is a conflict so the caller can
// reuse the existing row instead of reporting a failure.
func (s *Session) InsertTag(t domain.Tag) error {
	_, err := s.Execute(`INSERT INTO tags (id, name) VALUES (?1, ?2)`, t.ID, t.Name)
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

// RenameTag changes a tag's name, which must stay unique.
func (s *Session) RenameTag(id, name string) error {
	result, err := s.Execute(`UPDATE tags SET name = ?2 WHERE id = ?1`, id, name)
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	if err != nil {
		return err
	}
	if result.Changes == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// DeleteTag removes the tag and its resource associations; resources stay.
func (s *Session) DeleteTag(id string) error {
	result, err := s.Execute(`DELETE FROM tags WHERE id = ?1`, id)
	if err != nil {
		return err
	}
	if result.Changes == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// SetResourceTags replaces a resource's tags in one transaction. Missing tag
// identifiers are a conflict, so a half-applied set is impossible.
func (s *Session) SetResourceTags(resourceID string, tagIDs []string) error {
	statements := []sqlite.Statement{{SQL: `DELETE FROM resource_tags WHERE resource_id = ?1`, Args: []any{resourceID}}}
	for _, id := range tagIDs {
		statements = append(statements, sqlite.Statement{
			SQL:  `INSERT INTO resource_tags (resource_id, tag_id) VALUES (?1, ?2)`,
			Args: []any{resourceID, id},
		})
	}
	_, err := s.Transaction(statements)
	if err != nil {
		if isForeignKeyViolation(err) || isUniqueViolation(err) {
			return fmt.Errorf("%w：所选标签不存在或重复", domain.ErrConflict)
		}
		return err
	}
	return nil
}

// TagsOf lists the tags a resource carries.
func (s *Session) TagsOf(resourceID string) ([]domain.Tag, error) {
	rows, err := s.Query(`SELECT t.id, t.name FROM tags t JOIN resource_tags rt ON rt.tag_id = t.id
		WHERE rt.resource_id = ?1 ORDER BY t.name`, resourceID)
	if err != nil {
		return nil, err
	}
	list := make([]domain.Tag, 0, len(rows.Values))
	for _, values := range rows.Values {
		if len(values) != 2 {
			return nil, fmt.Errorf("标签行有 %d 列，预期 2 列", len(values))
		}
		list = append(list, domain.Tag{ID: asString(values[0]), Name: asString(values[1])})
	}
	return list, nil
}
