package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

func TestNavigationCountsReadsEveryScope(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "library.db")
	s := openTestStore(t, path)
	err := s.Access(ctx, func(db *Session) error {
		_, err := db.Transaction([]sqlite.Statement{
			{SQL: "INSERT INTO resources (id,type,name,uri,source_platform,reference_key,created_at,updated_at) VALUES ('f','FILE','文件','file:///tmp/f','darwin','darwin:/tmp/f',1,1)"},
			{SQL: "INSERT INTO resources (id,type,name,uri,source_platform,reference_key,created_at,updated_at) VALUES ('i','IMAGE','图片','file:///tmp/i','darwin','darwin:/tmp/i',1,1)"},
			{SQL: "INSERT INTO collections (id,name,created_at) VALUES ('c1','父',1)"},
			{SQL: "INSERT INTO collections (id,name,parent_id,created_at) VALUES ('c2','子','c1',1)"},
			{SQL: "INSERT INTO tags (id,name) VALUES ('t1','重要')"},
			{SQL: "INSERT INTO resource_collections VALUES ('f','c1')"},
			{SQL: "INSERT INTO resource_collections VALUES ('i','c2')"},
			{SQL: "INSERT INTO resource_tags VALUES ('i','t1')"},
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var counts NavigationCounts
	if err := s.Access(ctx, func(db *Session) error {
		var err error
		counts, err = db.NavigationCounts(time.UnixMilli(1_700_000_000_000))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if counts.Total != 2 {
		t.Errorf("总数 %d，预期 2", counts.Total)
	}
	if counts.ByType["FILE"] != 1 || counts.ByType["IMAGE"] != 1 {
		t.Errorf("类型计数不正确：%+v", counts.ByType)
	}
	if counts.ByCollection["c1"] != 1 || counts.ByCollection["c2"] != 1 {
		t.Errorf("集合计数不正确：%+v", counts.ByCollection)
	}
	if counts.ByTag["t1"] != 1 {
		t.Errorf("标签计数不正确：%+v", counts.ByTag)
	}
}
