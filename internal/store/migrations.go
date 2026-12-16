package store

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo/plugins/sqlite"
)

const (
	applicationID = 0x52485542 // RHUB
	schemaVersion = 2
)

var (
	ErrForeignDatabase = errors.New("该数据库不属于 Larder")
	ErrFutureVersion   = errors.New("数据库版本高于本程序支持的版本")
)

//go:embed migrations/*.sql
var migrations embed.FS

func migrate(ctx context.Context, db *sqlite.DB) error {
	foreignKeys, err := integer(ctx, db, "PRAGMA foreign_keys")
	if err != nil {
		return err
	}
	if foreignKeys != 1 {
		return errors.New("数据库未开启外键约束")
	}
	appID, err := integer(ctx, db, "PRAGMA application_id")
	if err != nil {
		return err
	}
	version, err := integer(ctx, db, "PRAGMA user_version")
	if err != nil {
		return err
	}
	if appID != 0 && appID != applicationID {
		return ErrForeignDatabase
	}
	if appID == applicationID && version > schemaVersion {
		return ErrFutureVersion
	}
	if appID == 0 || version == 0 {
		objects, err := integer(ctx, db, "SELECT count(*) FROM sqlite_schema WHERE name NOT GLOB 'sqlite_*'")
		if err != nil {
			return err
		}
		if objects != 0 || version != 0 {
			return ErrForeignDatabase
		}
	}
	for next := int(version) + 1; next <= schemaVersion; next++ {
		text, err := migrationScript(next)
		if err != nil {
			return err
		}
		if err := applyMigration(ctx, db, next, text); err != nil {
			return fmt.Errorf("迁移到版本 %d：%w", next, err)
		}
	}
	return nil
}

// migrationScript reads the script of one version. The version is the numeric
// prefix of its file name, so 001_initial.sql and 002_trash.sql are found
// without a table that would have to be kept in step with the directory.
func migrationScript(version int) (string, error) {
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return "", err
	}
	prefix := fmt.Sprintf("%03d_", version)
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasPrefix(entry.Name(), prefix) {
			data, err := migrations.ReadFile("migrations/" + entry.Name())
			return string(data), err
		}
	}
	return "", fmt.Errorf("找不到版本 %d 的迁移脚本", version)
}

func applyMigration(ctx context.Context, db *sqlite.DB, version int, script string) error {
	// 迁移为受控的单条 SQL 序列，不包含触发器或字符串内的分号。
	var batch []sqlite.Statement
	for sql := range strings.SplitSeq(script, ";") {
		if sql = strings.TrimSpace(sql); sql != "" {
			batch = append(batch, sqlite.Statement{SQL: sql})
		}
	}
	batch = append(batch,
		sqlite.Statement{SQL: fmt.Sprintf("PRAGMA application_id = %d", applicationID)},
		sqlite.Statement{SQL: fmt.Sprintf("PRAGMA user_version = %d", version)},
	)
	_, err := db.Transaction(ctx, batch)
	return err
}

func integer(ctx context.Context, db *sqlite.DB, sql string) (int64, error) {
	rows, err := db.Query(ctx, sql)
	if err != nil {
		return 0, err
	}
	if len(rows.Values) == 1 && len(rows.Values[0]) == 1 {
		if value, ok := rows.Values[0][0].(int64); ok {
			return value, nil
		}
	}
	return 0, fmt.Errorf("数据库未返回预期整数：%s", sql)
}
