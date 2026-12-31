# Larder

## Run and verify

- On macOS, launch from the repo root with `go tool mygo dev` (pinned in `go.mod`, no frontend
  build). Quit any running Larder instance before testing startup: closing a window only hides
  it, and a second launch hands off to the running process.
- Focused UI check: `CGO_ENABLED=0 go test ./internal/ui -run '^TestSearchKeywordCombinesWithNavigationFilter$' -count=1`.
  Reuse `newHarness(t)` and `waitIdle(t, h)` in `internal/ui/app_test.go`: they use a temporary
  SQLite library, drain queued UI updates, and advance the tester's virtual clock through search debounce.
- The macOS CI gates in `.github/workflows/ci.yml`:

  ```sh
  gofmt -l main.go main_e2e.go internal  # must print nothing
  go mod tidy -diff
  go vet ./...
  go vet -tags e2e .
  go tool mygo vet .
  CGO_ENABLED=0 go test ./... -count=1
  go test -race ./internal/... -count=1
  ```

- Opt-in 10,000-row search timing: `LARDER_PERF=1 go test ./internal/ui -run '^TestSearchPerformance$' -count=1 -v`.
  It includes the typing debounce and first draw. For screenshots, use the README's
  `TestRenderScreenshots` command with an existing `LARDER_SCREENSHOT_DIR` and `-count=1`.
- Use `scripts/package.sh` for verified macOS bundles (`-p darwin/universal` for both
  architectures); `mygo.json` sets the default output to `build/`.
- For real-window automation, build with `CGO_ENABLED=0 go build -tags e2e -o "$scratch/Larder" .`.
  Launch with `LARDER_DATA_DIR` pointing at a scratch directory and `MYGO_AUTOMATION` at a socket
  path. `LARDER_DIALOG_QUEUE` can supply main-window picker answers, one line per dialog; the app
  consumes lines by rewriting the file. Keep the `e2e` tag out of packaging.

## Code paths and invariants

- `main.go` recovers interrupted restores before opening the store, then wires all three windows
  to one `service.Library`. Resource rules live in `internal/service`, SQL in `internal/store`,
  and OS calls in `internal/platform`. Trash and purge change library records only.
- In `internal/ui`, view bodies run once per mount. Use reactive bindings for changing values
  and `Show`/`For`/`Dynamic` for changing structure. For plain model fields, follow
  `bound`/`tracked` and `bump()` (`Rev`). Do SQLite and blocking picker work off the UI thread;
  publish through `App.Post`/`Window.Update` and discard results for dead windows or superseded requests.
  `newHarness` cleanup fails tests when a view body reads an untracked signal, view/effect code writes
  a signal, or an effect never reads one. User-facing UI text and errors are Chinese; match that.
  For MyGo API details, find the pinned source via `go list -m -f '{{.Dir}}' github.com/egoist/mygo`
  and start with its `ui/doc.go`.
- `Store.Access` and `Store.Maintain` serialize whole operations on one SQLite connection. Keep
  read/check/write sequences inside one callback; don't retain its `Session`, use it from a
  goroutine, or re-enter the store from the callback.
- Schema changes require a new numbered SQL file in `internal/store/migrations/` and a
  `schemaVersion` bump in `internal/store/migrations.go`. The runner splits on semicolons, so
  trigger bodies and semicolons inside SQL strings won't work. See `internal/store/migration_test.go`
  for how to verify upgrades of existing libraries.
