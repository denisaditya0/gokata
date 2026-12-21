# Design proposal — Phase 14: run operations II (v1.4.0)

> **Status: proposal.** Nothing implemented. This is the DESIGN §13.1 handoff
> for phase 14; the tag-time handoff is `docs/handoffs/v1.4.0.md` when it ships.
> Units are `1.4.1`–`1.4.4` and close as the release **`v1.4.0`** (the repo's
> phase-unit numbering, not four releases).

## Problem

The v1.3.x line froze the schema/REST and hardened the core. Three operational
debts remain, each recorded as deferred in `docs/design-v1.3.0.md`:

1. **Store scans per request.** `/v1/runs` reads and filters every run, and
   `/metrics` rescans the whole store on every scrape. Pagination exists
   (`limit`/`offset`, `X-Total-Count`) but only trims an already-materialised
   list.
2. **The runner is serial by policy, not design.** `procs > 1` is rejected
   (`serve/server.go`, `mcp/tools.go`) although Ginkgo, the event splitter and
   the merge path all support parallel processes — the v1.3.3 CI job proves the
   suite side.
3. **Failure artifacts and prune races.** A suite that dies without a report
   leaves no `stderr.txt`; `Stderr`/`Stdout` capture is unbounded; and a reused
   checkout keeps its original mtime, so `prune` cannot distinguish it from an
   idle one.

## Scope

Additive only. No `suiteVersion` change, no breaking REST shape, no auth work
(identity/roles/audit are 2.0). All new store/runner capabilities sit behind
optional interfaces or new flags.

## Units

### 1.4.1 — store-side paging and counters

- New **optional** interfaces in `store`:
  - `PagedStore { ListPage(ctx, Page) ([]Run, int, error) }` with
    `Page{Limit, Offset int; Project, Ref, Status string}`; `int` is the
    filtered total, so `X-Total-Count` keeps its meaning.
  - `CounterStore { Counts(ctx) (map[string]map[string]int, error) }`
    (project → status → count) for `/metrics`.
- `store.FS` and `store/sqlite` implement both (sqlite with `GROUP BY` and
  `LIMIT/OFFSET`; fs caches counts and invalidates on `Put`/`Remove`/`Retain`).
- `serve` uses `PagedStore` when the store provides it and otherwise keeps the
  current `List` + `filterRuns` + `paginateRuns` path unchanged, so third-party
  store plugins are not broken by a new required method.
- `/metrics` uses `CounterStore`, else a 5s cached `List` snapshot. The
  `gokata_runs` gauge may lag one scrape; documented.
- **No API parameter changes** — `limit`/`offset`/project/ref filters already
  exist.

Gate: over a 1,000-run fixture, each page equals the in-memory result for the
same offset/limit/filter, `X-Total-Count` matches, and a plugin store without
the optional interfaces still serves `/v1/runs`. `/metrics` counters equal a
`List` count.

### 1.4.2 — runner parallelism

Ginkgo's parallel protocol is process-based and only the **Ginkgo CLI**
orchestrates it (the CLI hosts the server; a bare suite binary has no way to
join). Verified against ginkgo v2.37: `ginkgo -procs=2 suite.test` runs a
precompiled suite and aggregates its report.

- `RunRequest.Procs` is honored (currently rejected above 1). New
  `serve --max-procs` (default `runtime.NumCPU()`) caps it; `--binary` runs stay
  serial because the binary's module (and thus ginkgo version) is unknown.
- For repo-based runs, the runner builds the **suite-pinned** Ginkgo CLI in the
  checkout (`go build -o <cache>/ginkgo github.com/onsi/ginkgo/v2/ginkgo`),
  cached with the existing per-SHA build cache, then executes it with
  `cwd = checkout`, a **relative** suite path (Windows: an absolute drive path
  panics `relPath`), `--procs N`, and the aggregated `--json-report` path.
- Events: `events.streamPath` suffixes per worker whenever the
  `--ginkgo.parallel.process > 1` argument is present, including runner-owned
  streams. The runner writes `suite_start` to the base file, runs, appends
  `suite_end`, then `events.Merge`s; the CLI's aggregated JSON becomes
  `ginkgo.json`.
- Termination: Unix kills the CLI's process group (workers die with it);
  Windows keeps bounded `taskkill /T /F` (a job object is noted as a follow-up,
  not required for the gate).
- Console/queue: `Procs` is echoed on the run, and per-project caps still
  apply at the supervisor level.

Gate: a `--procs 2` run produces one merged stream whose `scenario_start` names
cover the model, one `ginkgo.json`, and exits 0 on CI; a hung run still kills
the whole tree; `--binary` + `procs 2` is rejected with a clear message.

### 1.4.3 — prune safety and failure artifacts

- `Workspace.Checkout` bumps the checkout directory's mtime on reuse (and the
  build dir on a cache hit), so `prune --older-than` only removes genuinely
  idle leaves. Existing checkouts become bump-safe after one reuse.
- `executor` bounds captured stdout/stderr (tail 64 KiB) instead of unbounded
  `bytes.Buffer`.
- When a run ends without `ginkgo.json` (crash, panic before report, compile
  failure), the runner stores `stderr.txt` (bounded tail) next to the other
  artifacts. `report`/`gate` tolerate a run with a stream but no report.

Gate: a checkout with an old mtime survives `prune` after being reused; a
binary that writes stderr and exits 1 with no report yields `stderr.txt`; a
chatty suite cannot grow executor memory past the cap.

### 1.4.4 — closer

Handoff, release notes, CHANGELOG, DESIGN/README/AGENTS, demo pin `v1.4.0`,
`v1.4.0`.

*Gate: paged and scanned listings agree; a two-process run yields one merged
stream and one report; a crashed suite leaves a diagnosable artifact; `prune`
cannot remove a recently reused checkout.*

## Later 1.4.x (candidates, not this release)

OpenAPI negative cases (`import --include-negative`), gate policy files,
per-project queue shares, workspace `prune --builds/--mirrors` and eviction,
`serve --metrics-addr`, MCP `get_trend`/`get_flakes`/`get_timings`, and the
httpx follow-ups (request-body cap, per-attempt signing, `QueryInt` integrality).

## Files

Expected: `store/store.go`, `store/fs.go`, `store/sqlite/*`, `serve/server.go`,
`serve/history.go`, `serve/metrics.go`, `serve/runner.go`, `executor/executor.go`
(+ `terminate_windows.go`), `events/events.go` (streamPath comment/test),
`workspace/workspace.go`, `cmd/gokata/{main,run}.go`, `mcp/tools.go`,
`docs/deployment.md`, this file, DESIGN §10.

## Risks

| Risk | Mitigation |
|---|---|
| New required `Store` method breaks plugins | Optional interfaces; `serve` type-asserts and falls back |
| Cursor/offset drift under concurrent writes | Offset stays the contract; counts are a snapshot and may move between pages (documented) |
| Ginkgo CLI/suite version skew | CLI built from the checkout's module; `--binary` excluded from parallel |
| Windows parallel path handling | Run with `cwd=checkout` and a relative suite path (verified locally) |
| Gauge staleness from cached counters | 5s bound, documented; `/metrics` remains unauthenticated by design |
| mtime bump defeats "prune idle" | Bump only on reuse, never on read-only checks |

## Verification

```powershell
gofmt -l . ; go build ./... ; go vet ./...
$env:GOKATA_MODE='scan'; go test -count=1 ./...
go run ./cmd/gokata serve --repo . --concurrency 2 --max-procs 2
# store fixture: 1,000 runs, compare paged vs in-memory
# runner: ginkgo -procs=2 via the runner, assert merged stream + one report
```

Plus the existing dogfood gates: `gokata suite` → `astx` → `lint` and the
`web/journey.json` diff.
