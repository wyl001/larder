package store

import (
	"errors"
	"fmt"
	"time"

	"github.com/wyl001/larder/internal/domain"

	"github.com/egoist/mygo/plugins/sqlite"
)

// NewResource is what the service asks the store to write for a new
// resource: the identity of its reference, the fields the user set, and the
// metadata read once when the resource was saved.
type NewResource struct {
	domain.Resource
	ReferenceKey   string
	SourcePlatform string
	// Metadata is stored JSON, empty for none. It describes the file as it
	// was when saved; it is not a copy of the file or a check of it.
	Metadata string
	// SearchText is the folded text the search compares against: name,
	// readable path, address and note already lowercased by the service.
	SearchText string
}

// timeLayout is how timestamps are stored: UTC unix milliseconds, so the
// ordering of two edits survives a change of time zone.
func nowMillis(t time.Time) int64 { return t.UTC().UnixMilli() }

func fromMillis(v int64) time.Time { return time.UnixMilli(v).UTC() }

const resourceColumns = `SELECT id, type, name, uri, description, status, created_at, updated_at,
	last_opened_at, last_checked_at, deleted_at FROM resources`

// FindByReference returns the resource whose reference key matches, if any.
func (s *Session) FindByReference(key string) (domain.Resource, bool, error) {
	rows, err := s.Query(resourceColumns+` WHERE reference_key = ?1`, key)
	if err != nil {
		return domain.Resource{}, false, err
	}
	if len(rows.Values) == 0 {
		return domain.Resource{}, false, nil
	}
	resource, err := decodeResource(rows.Values[0])
	return resource, err == nil, err
}

// Get returns one resource by id.
func (s *Session) Get(id string) (domain.Resource, error) {
	rows, err := s.Query(resourceColumns+` WHERE id = ?1`, id)
	if err != nil {
		return domain.Resource{}, err
	}
	if len(rows.Values) == 0 {
		return domain.Resource{}, domain.ErrNotFound
	}
	return decodeResource(rows.Values[0])
}

func decodeResource(values []any) (domain.Resource, error) {
	if len(values) != 11 {
		return domain.Resource{}, fmt.Errorf("资源行有 %d 列，预期 11 列", len(values))
	}
	text := func(i int) string {
		switch v := values[i].(type) {
		case string:
			return v
		case nil:
			return ""
		default:
			return fmt.Sprint(v)
		}
	}
	integer := func(i int) (int64, error) {
		v, ok := values[i].(int64)
		if !ok {
			return 0, fmt.Errorf("第 %d 列不是整数：%T", i+1, values[i])
		}
		return v, nil
	}
	optional := func(i int) (*time.Time, error) {
		if values[i] == nil {
			return nil, nil
		}
		v, err := integer(i)
		if err != nil {
			return nil, err
		}
		t := fromMillis(v)
		return &t, nil
	}
	created, err := integer(6)
	if err != nil {
		return domain.Resource{}, err
	}
	updated, err := integer(7)
	if err != nil {
		return domain.Resource{}, err
	}
	opened, err := optional(8)
	if err != nil {
		return domain.Resource{}, err
	}
	checked, err := optional(9)
	if err != nil {
		return domain.Resource{}, err
	}
	deleted, err := optional(10)
	if err != nil {
		return domain.Resource{}, err
	}
	return domain.Resource{
		ID:        text(0),
		Type:      domain.Type(text(1)),
		Name:      text(2),
		URI:       text(3),
		Note:      text(4),
		Status:    domain.Status(text(5)),
		CreatedAt: fromMillis(created),
		UpdatedAt: fromMillis(updated),
		OpenedAt:  opened,
		CheckedAt: checked,
		DeletedAt: deleted,
	}, nil
}

// InsertResource writes a new resource. A reference unique-key conflict is
// reported as domain.ErrConflict, so the service can return the existing
// record instead of creating a duplicate.
func (s *Session) InsertResource(r NewResource) error {
	metadata, searchText := r.Metadata, r.SearchText
	if metadata == "" {
		metadata = "{}"
	}
	_, err := s.Execute(`INSERT INTO resources
		(id, type, name, uri, source_platform, reference_key, description, metadata, search_text, status, created_at, updated_at)
		VALUES (?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12)`,
		r.ID, string(r.Type), r.Name, r.URI, r.SourcePlatform, r.ReferenceKey, r.Note, metadata, searchText,
		string(r.Status), nowMillis(r.CreatedAt), nowMillis(r.UpdatedAt))
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	return err
}

// UpdateDetails changes only what the user edits: the name and the note,
// together with the search text that derives from them.
func (s *Session) UpdateDetails(id, name, note string, updated time.Time, searchText string) error {
	result, err := s.Execute(`UPDATE resources SET name = ?2, description = ?3, search_text = ?4, updated_at = ?5 WHERE id = ?1`,
		id, name, note, searchText, nowMillis(updated))
	if err != nil {
		return err
	}
	if result.Changes == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// UpdateStatus records a check only if the resource still has the reference
// and edit version the check was made for. A stale check (the user relocated
// or edited meanwhile) changes nothing and reports false.
func (s *Session) UpdateStatus(id, uri string, updated time.Time, status domain.Status, checked time.Time) (bool, error) {
	result, err := s.Execute(`UPDATE resources SET status = ?4, last_checked_at = ?5
		WHERE id = ?1 AND uri = ?2 AND updated_at = ?3`,
		id, uri, nowMillis(updated), string(status), nowMillis(checked))
	if err != nil {
		return false, err
	}
	return result.Changes > 0, nil
}

// Relocate replaces the reference of a resource, keeping its identity and
// everything the user wrote. The caller checks the new path before calling,
// so the record is ACTIVE and its check time is that check: the status
// describes the path now stored, not the one that was replaced.
//
// The search text is replaced in the same statement: the old path must not
// stay searchable once the record points somewhere else, and the new one must
// be found without a later edit.
func (s *Session) Relocate(id, expectedURI, uri, referenceKey, sourcePlatform, searchText string, updated, checked time.Time) error {
	result, err := s.Execute(`UPDATE resources
		SET uri = ?3, reference_key = ?4, source_platform = ?5, search_text = ?6, status = 'ACTIVE',
		    last_checked_at = ?7, updated_at = ?8
		WHERE id = ?1 AND uri = ?2`,
		id, expectedURI, uri, referenceKey, sourcePlatform, searchText, nowMillis(checked), nowMillis(updated))
	if isUniqueViolation(err) {
		return domain.ErrConflict
	}
	if err != nil {
		return err
	}
	if result.Changes == 0 {
		// Either the record is gone or its reference changed after the
		// caller read it; both mean the caller must look again.
		return domain.ErrNotFound
	}
	return nil
}

// ResourceMetadata returns the stored metadata JSON of one resource. It is
// read for the page title and icon saved with a website; the row's own
// identity stays the reference key.
func (s *Session) ResourceMetadata(id string) (string, error) {
	rows, err := s.Query(`SELECT metadata FROM resources WHERE id = ?1`, id)
	if err != nil {
		return "", err
	}
	if len(rows.Values) == 0 {
		return "", domain.ErrNotFound
	}
	if len(rows.Values[0]) != 1 {
		return "", fmt.Errorf("元数据行有 %d 列，预期 1 列", len(rows.Values[0]))
	}
	return asString(rows.Values[0][0]), nil
}

// MarkOpened records that the user asked the system to open the resource.
// It does not change the edit version: opening is not an edit.
func (s *Session) MarkOpened(id string, at time.Time) error {
	result, err := s.Execute(`UPDATE resources SET last_opened_at = ?2 WHERE id = ?1`, id, nowMillis(at))
	if err != nil {
		return err
	}
	if result.Changes == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// SetResourceTimes writes the optional timestamps an import carries. They are
// separate from InsertResource because opening and checking are not edits: a
// record restored or imported with its history keeps the edit version the
// export described.
func (s *Session) SetResourceTimes(id string, openedAt, checkedAt *time.Time) error {
	var opened, checked any
	if openedAt != nil {
		opened = nowMillis(*openedAt)
	}
	if checkedAt != nil {
		checked = nowMillis(*checkedAt)
	}
	result, err := s.Execute(`UPDATE resources SET last_opened_at = ?2, last_checked_at = ?3 WHERE id = ?1`,
		id, opened, checked)
	if err != nil {
		return err
	}
	if result.Changes == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// DeleteResource moves the record to the recycle bin: it keeps its row, its
// note, its collections and its tags so RestoreResource can bring all of them
// back. It never touches the file the record referred to.
func (s *Session) DeleteResource(id string, deleted time.Time) error {
	result, err := s.Execute(`UPDATE resources SET deleted_at = ?2 WHERE id = ?1 AND deleted_at IS NULL`,
		id, nowMillis(deleted))
	if err != nil {
		return err
	}
	if result.Changes == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// RestoreResource takes a record out of the recycle bin. Its identity and
// everything the user wrote are unchanged.
func (s *Session) RestoreResource(id string) error {
	result, err := s.Execute(`UPDATE resources SET deleted_at = NULL WHERE id = ?1 AND deleted_at IS NOT NULL`, id)
	if err != nil {
		return err
	}
	if result.Changes == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// PurgeResource removes one trashed record and its associations for good. It
// refuses a record that is not in the recycle bin, so the permanent delete can
// only follow an explicit move to the bin.
func (s *Session) PurgeResource(id string) error {
	result, err := s.Execute(`DELETE FROM resources WHERE id = ?1 AND deleted_at IS NOT NULL`, id)
	if err != nil {
		return err
	}
	if result.Changes == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// PurgeDeleted empties the recycle bin and reports how many records it
// removed. The associations follow the rows through the foreign keys.
func (s *Session) PurgeDeleted() (int, error) {
	result, err := s.Execute(`DELETE FROM resources WHERE deleted_at IS NOT NULL`)
	if err != nil {
		return 0, err
	}
	return int(result.Changes), nil
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	var sqlErr *sqlite.Error
	if errors.As(err, &sqlErr) {
		// 2067 is SQLITE_CONSTRAINT_UNIQUE, 1555 SQLITE_CONSTRAINT_PRIMARYKEY.
		return sqlErr.ExtendedCode == 2067 || sqlErr.ExtendedCode == 1555
	}
	return false
}

// isCheckViolation reports a failed CHECK constraint, which for collections
// means a parent pointing at the row itself.
func isCheckViolation(err error) bool {
	if err == nil {
		return false
	}
	var sqlErr *sqlite.Error
	if errors.As(err, &sqlErr) {
		// 275 is SQLITE_CONSTRAINT_CHECK.
		return sqlErr.ExtendedCode == 275
	}
	return false
}

// isForeignKeyViolation reports a foreign key that could not be satisfied or
// that blocks a delete.
func isForeignKeyViolation(err error) bool {
	if err == nil {
		return false
	}
	var sqlErr *sqlite.Error
	if errors.As(err, &sqlErr) {
		// 787 is SQLITE_CONSTRAINT_FOREIGNKEY.
		return sqlErr.ExtendedCode == 787
	}
	return false
}

// SearchTextless returns the resources whose stored search text is empty:
// rows written before every write path maintained it. They are read once at
// startup so their search text can be rebuilt.
func (s *Session) SearchTextless() ([]domain.Resource, error) {
	rows, err := s.Query(resourceColumns + ` WHERE search_text = ''`)
	if err != nil {
		return nil, err
	}
	list := make([]domain.Resource, 0, len(rows.Values))
	for _, values := range rows.Values {
		resource, err := decodeResource(values)
		if err != nil {
			return nil, err
		}
		list = append(list, resource)
	}
	return list, nil
}

// RebuildSearchTexts rewrites the search text of the given resources in one
// transaction, so a rebuild either lands whole or not at all.
func (s *Session) RebuildSearchTexts(updates map[string]string) error {
	if len(updates) == 0 {
		return nil
	}
	statements := make([]sqlite.Statement, 0, len(updates))
	for id, text := range updates {
		statements = append(statements, sqlite.Statement{
			SQL:  `UPDATE resources SET search_text = ?2 WHERE id = ?1`,
			Args: []any{id, text},
		})
	}
	_, err := s.Transaction(statements)
	return err
}
