package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/wyl001/larder/internal/domain"

	"github.com/egoist/mygo/plugins/sqlite"
)

// ErrCorruptBackup reports a backup whose contents do not describe a library:
// the file is not readable SQLite, its pages fail the integrity check, or a
// row points at a missing row.
var ErrCorruptBackup = errors.New("备份文件已损坏或不完整")

// ErrRestoreSameLibrary reports a restore asked to replace the library with
// itself.
var ErrRestoreSameLibrary = errors.New("不能把当前收藏库恢复为它自己")

// Snapshot is one consistent read of the whole library: the rows a backup
// export or a restore check describes. It is read inside one Maintain
// callback, so the five parts belong to the same moment instead of to five
// queries that could straddle a write.
type Snapshot struct {
	Resources   []domain.Resource
	Collections []domain.Collection
	Tags        []domain.Tag
	// CollectionsOf and TagsOf hold (resource id, collection id) and
	// (resource id, tag id) pairs, in a stable order.
	CollectionsOf [][2]string
	TagsOf        [][2]string
}

// SnapshotOf reads the whole library while ordinary access waits.
func (s *Store) SnapshotOf(ctx context.Context) (Snapshot, error) {
	var snapshot Snapshot
	err := s.Maintain(ctx, func(session *Session) error {
		var err error
		if snapshot.Resources, err = session.allResources(); err != nil {
			return err
		}
		if snapshot.Collections, err = session.ListCollections(); err != nil {
			return err
		}
		if snapshot.Tags, err = session.ListTags(); err != nil {
			return err
		}
		if snapshot.CollectionsOf, err = session.collectionPairs(); err != nil {
			return err
		}
		snapshot.TagsOf, err = session.tagPairs()
		return err
	})
	return snapshot, err
}

// allResources reads every active resource, newest first. The recycle bin is
// not part of an export: its records are already deleted, and exporting them
// would make a later import bring them back as ordinary records. The readable
// path is left to the service, which owns the URI conversion.
func (s *Session) allResources() ([]domain.Resource, error) {
	rows, err := s.Query(resourceColumns + ` WHERE deleted_at IS NULL ORDER BY created_at DESC, id DESC`)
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

func (s *Session) collectionPairs() ([][2]string, error) {
	return s.pairs(`SELECT resource_id, collection_id FROM resource_collections ORDER BY resource_id, collection_id`)
}

func (s *Session) tagPairs() ([][2]string, error) {
	return s.pairs(`SELECT resource_id, tag_id FROM resource_tags ORDER BY resource_id, tag_id`)
}

func (s *Session) pairs(sql string) ([][2]string, error) {
	rows, err := s.Query(sql)
	if err != nil {
		return nil, err
	}
	list := make([][2]string, 0, len(rows.Values))
	for _, values := range rows.Values {
		if len(values) != 2 {
			return nil, fmt.Errorf("关联行有 %d 列，预期 2 列", len(values))
		}
		list = append(list, [2]string{asString(values[0]), asString(values[1])})
	}
	return list, nil
}

// ValidateLibraryFile checks a file as a candidate library without writing to
// it: the application identifier, the schema version this program can read,
// page integrity and every association. It is what a restore checks the
// backup for before it touches the active library.
//
// The file is opened read-only, so a rejected candidate is left exactly as the
// user had it.
func ValidateLibraryFile(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("%w：%v", ErrCorruptBackup, err)
	}
	defer db.Close()
	appID, err := integer(ctx, db, "PRAGMA application_id")
	if err != nil {
		return fmt.Errorf("%w：%v", ErrCorruptBackup, err)
	}
	if appID != applicationID {
		return ErrForeignDatabase
	}
	version, err := integer(ctx, db, "PRAGMA user_version")
	if err != nil {
		return fmt.Errorf("%w：%v", ErrCorruptBackup, err)
	}
	if version > schemaVersion {
		return ErrFutureVersion
	}
	if version == 0 {
		return fmt.Errorf("%w：文件没有版本信息", ErrCorruptBackup)
	}
	integrity, err := integrityCheck(ctx, db)
	if err != nil {
		return err
	}
	if integrity != "ok" {
		return fmt.Errorf("%w：%s", ErrCorruptBackup, integrity)
	}
	broken, err := brokenAssociations(ctx, db)
	if err != nil {
		return err
	}
	if broken > 0 {
		return fmt.Errorf("%w：有 %d 条关联指向不存在的记录", ErrCorruptBackup, broken)
	}
	// A file can carry this product's identifier and version and still hold
	// no library at all. Restoring it would replace a real library with an
	// empty one, so the tables a library must have are checked by name.
	missing, err := missingTables(ctx, db)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w：缺少表 %s", ErrCorruptBackup, strings.Join(missing, "、"))
	}
	return nil
}

// requiredTables are the tables every library version has. A backup without
// them is not a library this program can restore.
var requiredTables = []string{
	"resources", "collections", "tags", "resource_collections", "resource_tags",
}

// missingTables names the required tables a file does not have.
func missingTables(ctx context.Context, db *sqlite.DB) ([]string, error) {
	rows, err := db.Query(ctx, "SELECT name FROM sqlite_schema WHERE type = 'table'")
	if err != nil {
		return nil, fmt.Errorf("%w：%v", ErrCorruptBackup, err)
	}
	present := make(map[string]bool, len(rows.Values))
	for _, values := range rows.Values {
		if len(values) == 1 {
			present[asString(values[0])] = true
		}
	}
	var missing []string
	for _, name := range requiredTables {
		if !present[name] {
			missing = append(missing, name)
		}
	}
	return missing, nil
}

// integrityCheck runs SQLite's own check and returns its first line, which is
// "ok" for a sound file.
func integrityCheck(ctx context.Context, db *sqlite.DB) (string, error) {
	rows, err := db.Query(ctx, "PRAGMA integrity_check")
	if err != nil {
		return "", fmt.Errorf("%w：%v", ErrCorruptBackup, err)
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return "", fmt.Errorf("%w：完整性检查没有结果", ErrCorruptBackup)
	}
	return asString(rows.Values[0][0]), nil
}

// brokenAssociations counts rows of the association tables that point at
// records the same file does not have.
func brokenAssociations(ctx context.Context, db *sqlite.DB) (int64, error) {
	rows, err := db.Query(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return 0, fmt.Errorf("%w：%v", ErrCorruptBackup, err)
	}
	return int64(len(rows.Values)), nil
}
