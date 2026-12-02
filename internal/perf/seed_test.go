package perf

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/wyl001/larder/internal/store"
)

// TestSeedLibrary fills a library at LARDER_PERF_DB with the fixed
// sample, for the real-window measurement: the application opens the same
// file afterwards. It does nothing unless the variable is set, so the normal
// test run never writes a large database.
//
//	LARDER_PERF_DB=/tmp/rh-perf/larder.db go test ./internal/perf -run TestSeedLibrary -v
func TestSeedLibrary(t *testing.T) {
	path := os.Getenv("LARDER_PERF_DB")
	if path == "" {
		t.Skip("未设置 LARDER_PERF_DB，跳过样本库写入")
	}
	ctx := context.Background()
	db, err := store.Open(ctx, path)
	if err != nil {
		t.Fatalf("打开样本库：%v", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("关闭样本库：%v", err)
		}
	}()
	dataset, err := Seed(ctx, db, Scope)
	if err != nil {
		t.Fatalf("写入样本：%v", err)
	}
	fmt.Printf("已写入 %d 条资源、%d 个集合、%d 个标签到 %s\n",
		dataset.Resources, len(dataset.Collections), len(dataset.Tags), path)
}
