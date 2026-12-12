package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/perf"
	"github.com/wyl001/larder/internal/service"
	"github.com/wyl001/larder/internal/store"

	goui "github.com/egoist/mygo/ui"
)

// TestSearchPerformance measures the approved requirement 11 baseline: at the
// 10,000-resource acceptance size, the time from the last text input until the
// first screen of results is published and drawn stays under 500 ms for 95%
// of the fixed queries.
//
// It is skipped in ordinary runs because it writes a 10,000-row library; set
// LARDER_PERF=1 to measure. The measurement includes the typing pause,
// the query, the publish and the frame build: it does not measure only the
// database read.
func TestSearchPerformance(t *testing.T) {
	if os.Getenv("LARDER_PERF") != "1" {
		t.Skip("设置 LARDER_PERF=1 后才测量 1 万条搜索性能")
	}
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "library.db")
	db, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	seedStarted := time.Now()
	dataset, err := perf.Seed(ctx, db, perf.Scope)
	if err != nil {
		t.Fatal(err)
	}
	seedDuration := time.Since(seedStarted)

	queue := &updates{}
	app := &App{
		Context: ctx,
		Library: service.New(db),
		Query:   DefaultQuery(),
		Ready:   true,
		Live:    func() bool { return true },
		Publish: queue.push,
		Choose:  func(domain.Type) (string, error) { return "", nil },
	}
	tester := goui.NewTester(app.View, 1280, 860)
	h := &harness{app: app, queue: queue, tester: tester, dir: t.TempDir(), db: db}
	waitIdle(t, h)

	t.Logf("样本：%d 条资源、%d 个集合、%d 个标签；写入耗时 %v", dataset.Resources, len(dataset.Collections), len(dataset.Tags), seedDuration)
	t.Logf("环境：%s", environment())
	t.Logf("资源类型分布：%s", typeDistribution(t, ctx, db))

	const repeats = 5
	type result struct {
		name      string
		count     int
		durations []time.Duration
	}
	results := make([]result, 0, len(dataset.Queries()))
	all := make([]time.Duration, 0, repeats*len(dataset.Queries()))
	for _, spec := range dataset.Queries() {
		durations := make([]time.Duration, 0, repeats)
		for rep := range repeats {
			query := spec.Query
			keyword := strings.TrimSpace(query.Keyword)
			app.Query = query
			app.Keyword.Set(keyword)
			app.appliedKeyword = ""

			started := time.Now()
			if keyword != "" {
				// The same two steps the window takes: a frame notices the
				// typed keyword and asks for the pause to end, and the frame
				// at the pause starts the query.
				tester.Frame()
				tester.Advance(queryPause)
			} else {
				app.queryEdited()
			}
			waitSearchPublished(t, h)
			// The publish only changes the model; the result is on screen
			// once a frame drew it.
			tester.Frame()
			queue.drain()

			duration := time.Since(started)
			if keyword != "" {
				// The tester's clock is virtual, so add the pause the real
				// window spends waiting for the typing to settle.
				duration += queryPause
			}
			durations = append(durations, duration)
			all = append(all, duration)
			_ = rep
		}
		count := len(app.Items)
		// A query that matches nothing measures an empty scan; the sample must
		// keep every fixed query meaningful (the deliberate miss aside), or
		// the measurement would not describe search over results.
		if count == 0 && spec.Name != "未命中" {
			t.Errorf("查询 %q 在样本中没有命中，无法代表结果绘制成本", spec.Name)
		}
		results = append(results, result{name: spec.Name, count: count, durations: durations})
	}

	for _, r := range results {
		first := r.durations[0]
		later := p95(r.durations[1:])
		t.Logf("%-22s 命中 %4d 条  首次 %6.1f ms  后续 p95 %6.1f ms", r.name, r.count, millis(first), millis(later))
	}
	overall := p95(all)
	t.Logf("全部 %d 次查询 p95：%.1f ms（目标 ≤ 500 ms）", len(all), millis(overall))
	if overall > 500*time.Millisecond {
		t.Errorf("1 万条搜索 p95 为 %.1f ms，超过 500 ms 目标", millis(overall))
	}
}

// waitSearchPublished waits until the query's page is on the app model.
func waitSearchPublished(t *testing.T, h *harness) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		h.queue.drain()
		if !h.app.Searching.Peek() {
			if h.app.SearchError.Peek() != "" {
				t.Fatalf("查询失败：%s", h.app.SearchError.Peek())
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("查询没有完成")
		}
		time.Sleep(200 * time.Microsecond)
	}
}

func p95(samples []time.Duration) time.Duration {
	if len(samples) == 0 {
		return 0
	}
	sorted := append([]time.Duration(nil), samples...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	index := (len(sorted)*95 + 99) / 100 // nearest rank, at least the first
	if index > len(sorted) {
		index = len(sorted)
	}
	return sorted[index-1]
}

func millis(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// typeDistribution counts the sample's kinds, for the measurement record.
func typeDistribution(t *testing.T, ctx context.Context, db *store.Store) string {
	t.Helper()
	var parts []string
	err := db.Access(ctx, func(session *store.Session) error {
		rows, err := session.Query(`SELECT type, count(*) FROM resources GROUP BY type ORDER BY type`)
		if err != nil {
			return err
		}
		for _, values := range rows.Values {
			parts = append(parts, fmt.Sprintf("%v=%v", values[0], values[1]))
		}
		return nil
	})
	if err != nil {
		return "读取失败：" + err.Error()
	}
	return strings.Join(parts, " ")
}

// environment describes the machine the measurement ran on. It reads the
// system description where the platform offers one, and never fails the test.
func environment() string {
	parts := []string{runtime.GOOS + "/" + runtime.GOARCH, fmt.Sprintf("%d CPU", runtime.NumCPU())}
	for _, probe := range [][]string{
		{"sysctl", "-n", "machdep.cpu.brand_string"},
		{"sysctl", "-n", "hw.memsize"},
		{"sw_vers", "-productVersion"},
	} {
		out, err := exec.Command(probe[0], probe[1:]...).Output()
		if err != nil {
			continue
		}
		if value := strings.TrimSpace(string(out)); value != "" {
			parts = append(parts, probe[0]+" "+probe[1]+"="+value)
		}
	}
	return strings.Join(parts, "；")
}
