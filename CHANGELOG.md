# Changelog

All notable user-facing changes to Gokata. Entries from `v1.0.0` follow
Semantic Versioning on the Go module, REST `/v1` and `suiteVersion` axes.

## [1.4.7] - 2027-01-02

Review fixes: provider merge, service host resolution, transport defaults.

### Fixed

- `pkg/hooks` `ApplyProviders` no longer lets a provider that sets only one
  field (e.g. `BaseURL`) zero out base `Retry`, `MaxBodyBytes`, or HTTP
  transport settings. Providers mark the fields they set; unset fields keep
  their base values. TLS merge now honors `InsecureSkipVerify`; provider
  `ServiceHosts` are deduplicated by name + base URL.
- `pkg/hooks.GetProviders` returns a copy, so callers cannot mutate the
  registry. `Config.Clone` deep-copies label `Enum` slices.
- `httpx` resolves `service_hosts` failover groups by lowest `priority`
  (lowest wins, ties keep declaration order), matching the documented
  behavior. The per-host `timeout` is now applied as a request deadline.
- `httpx.NewTransport` restores the default `MaxIdleConnsPerHost` of 10
  (regressed to Go's default of 2 in v1.4.1) when the setting is absent.
- `gokata.yml` validation rejects negative `service_hosts.*.priority`.
- The HTTP example picks the lowest-priority host, consistent with the docs.

### Added

- `gokata gate` reports the run's label filter (`filter=...` in text output,
  `filter` in JSON) so a smoke run is distinguishable from a full-suite run.

## [1.4.6] - 2027-01-02

### Changed

- Console demo snapshots (and the live console) collapse the sidebar below
  900px behind a hamburger toggle on a compact header. Pure CSS: the checkbox
  pattern needs no script, so snapshots stay inert and the `script-src 'self'`
  CSP is untouched.

## [1.4.5] - 2026-12-29

Label-driven suite slicing: run scope, lint guard, and demo polish.

### Added

- `store.Run.Filter` records the `--label-filter` that produced a run, so a
  smoke run is distinguishable from a full-suite run in run history.
- Label lint rule `W110`: a label value used in more than one namespace warns,
  because Ginkgo labels are flat and `--label-filter=<value>` selects both.
- Demo scaffold shows `service_base_urls`, `database`, and retry tuning in the
  generated `gokata.yml`; scaffold module pins bumped.

## [1.4.4] - 2026-12-28

Ginkgo V2 engine upgrade and workflow improvements.

### Added

- Upgraded `github.com/onsi/ginkgo/v2` from `v2.37.0` to `v2.40.1`:
  - Batched test suite compilation (`go test -c`), significantly reducing CI build times.
  - Improved signal forwarding (`SIGTERM`/`SIGINT`) to parallel worker processes for clean test teardowns.
- Separated `release.yml` workflow from `ci.yml`:
  - `ci.yml` runs only on pull requests and `main` branch pushes.
  - `release.yml` runs exclusively on version tag pushes (`v*`), creating GitHub releases without running redundant test suites.
- Added SHA-based concurrency guards (`ci-${{ github.ref }}`) to prevent duplicate or colliding runs.

## [1.4.3] - 2026-12-27

### Added
- `stderr.txt` artifact when a suite leaves no report.

### Changed
- Captured stdout/stderr is a 64 KiB tail, not unbounded.

## [1.4.2] - 2026-12-27

### Added
- Config documentation generator (`gokata doc`).

## [1.4.1] - 2026-12-27

Patch release with database and enhanced HTTP configuration features. Additive; `suiteVersion` and REST `/v1` unchanged.

### Added

- **Database configuration support.** Multiple named database connections with advanced connection pooling:
  - Driver and DSN settings with environment variable interpolation
  - Connection pooling (MaxOpenConns, MaxIdleConns)
  - Connection lifetime settings (ConnMaxLifetime, ConnMaxIdleTime)
  - Ping timeout configuration
  - `dbx` package as a thin wrapper around `database/sql`
- **Enhanced HTTP transport configuration.** Fine-grained control over HTTP transport settings:
  - MaxIdleConns
  - IdleConnTimeout
  - TLSHandshakeTimeout
  - ExpectContinueTimeout
  - MaxIdleConnsPerHost
- **Service host configuration.** Multiple hosts per service with load balancing:
  - Name, BaseURL, Timeout, and Priority fields
  - Priority-based host selection
  - Failover support
- **Keyword kind registration.** Register services with different kinds:
  - `KindHTTP` for HTTP services (default)
  - `KindDatabase` for database services
  - Extensible for future kinds
- `dbx/request` and `dbx/response`: pure SQL statement builder and typed result
  value; `dbx.DB.Execute` returns rows (`Decode`, `DecodeAll`, `Count`, typed
  column accessors) or exec results (`RowsAffected`, `LastInsertId`).
- Kind-agnostic assertions in `validate`: `Equal`, `Exists`, `NotEmpty`,
  `GreaterThan`, `Len`, `Field`, `FieldExists`, `Matches`, `JSONSchema` over
  plain Go values, requiring no JMESPath expression.
- `pkg/hooks`: opt-in configuration provider registry for client code;
  `config.Load` does not call it automatically.

### Configuration Examples

```yaml
# Database configuration
database:
  billing:
    driver: postgres
    dsn: ${BILLING_DSN}
    max_open_conns: 10
    max_idle_conns: 5
    conn_max_lifetime: 30m
    conn_max_idle_time: 5m
    ping_timeout: 3s
  orders:
    driver: mysql
    dsn: ${ORDERS_DSN}

# HTTP transport configuration
http_transport:
  max_idle_conns: 100
  idle_conn_timeout: 90s
  tls_handshake_timeout: 10s
  expect_continue_timeout: 1s
  max_idle_conns_per_host: 10

# Service hosts configuration
service_hosts:
  - name: billing-api
    base_url: https://billing-primary.example.com
    timeout: 30s
    priority: 1
  - name: billing-api
    base_url: https://billing-backup.example.com
    timeout: 30s
    priority: 2
```

## [1.4.0] - 2026-12-22

Phase 14: run operations II. Additive; `suiteVersion` and REST `/v1` unchanged.

### Added

- Optional `store.PagedStore`/`store.CounterStore`: the filesystem backend keeps
  a generation-guarded run index and SQLite filters/counts in SQL, so
  `GET /v1/runs` paging and `/metrics` no longer scan the whole store. Store
  plugins need no change (`List` fallback).
- Parallel runs: `procs` on `POST /v1/runs`, `serve --max-procs` (default CPU
  count). `procs > 1` runs the suite's own Ginkgo CLI (built from the checkout,
  cached by SHA), merges per-worker event streams and stores the aggregated
  `ginkgo.json`.
- `stderr.txt` artifact when a suite leaves no report.

### Changed

- Captured stdout/stderr is a 64 KiB tail, not unbounded.
- Checkout and build-cache reuse bump the directory mtime, so `gokata prune`
  cannot treat a live workflow as idle (an idle cron with a generous age is
  still the documented posture).
- `procs > 1` is rejected for `--binary` and MCP runs before a run is recorded;
  `POST /v1/runs` caps it at `--max-procs`.

## [1.3.4] - 2026-12-21

### Fixed

- Regenerated `web/journey.json` for the service-qualified dataflow deps added
  in `v1.3.3`; the dogfood dashboard contract was stale. No library change.

## [1.3.3] - 2026-12-21

### Fixed

- `httpx`: base URL and relative target are joined with exactly one slash (a
  missing `/` used to produce a different host); `Retry-After` is capped at
  24h (huge seconds overflowed to an immediate retry); multipart and `Raw`
  content types reject CR/LF; an invalid `proxy:` errors instead of silently
  using the environment proxy; a broken `gokata.yml` is reported in base URL
  errors.
- `astx`: endpoint names with digits are stable (`GetHTTP2Status` →
  `get-http2-status`).
- `suite`: the Go loader resolves `RunScenarios` variables across files and
  package-level `var` declarations, and errors on an unresolved argument
  instead of dropping scenarios; dataflow deps carry `fromService`/`toService`.
- `events`: `gokata suite --events` merges per-worker streams before reading;
  `events.Merge` is a no-op without parts.
- `registry.ValidateServices` returns an error instead of printing and
  `os.Exit` (parallel workers no longer hang in synchronized phase 1).

### Added

- Lint `K004` (fixture key no scenario provides) and `K005` (service directory
  without an `Execute*` method), plus a test that DESIGN §4.3 and the code
  literals agree.
- `suite.RunOrderedScenarios` for hand-written Go suites.
- `parallel-suite` CI job (reference suite under `ginkgo -procs=2`).
- `docs/vocabulary.md`.

### Changed

- `suite.Dep` gains `fromService`/`toService`, `astx.Scan` gains `services`,
  `httpx.Client` gains `ConfigError` — all additive.
- `registry.ValidateServices(...)` now returns `error`; statement calls compile
  unchanged.
- Multipart/Raw content types containing CR or LF now error.

### Performance

- Redaction takes one environment snapshot per exchange instead of one per
  value.

## [1.3.2] - 2026-12-21

### Fixed

- Console project model pages no longer fetch the remote on every request:
  models are reused for `--model-refresh` (1m default).
- Model loading reads only `authoring.source` from a checkout; it no longer
  validates or reads the client's TLS `ca_file`/`cert_file`.
- Suite source directories are bounded at 256 files / 16 MiB before parsing.
- The supervisor registers its WaitGroup entry under the dispatch lock,
  removing an `Add`/`Wait` race at shutdown; `/v1/queue` live runs are sorted.
- `gokata import openapi` rejects specs over 16 MiB and stray arguments.

### Changed

- `serve --model-refresh DUR` controls project model reuse.

## [1.3.1] - 2026-12-21

### Fixed

- `serve --repo`: the console's journey and scenarios pages returned 400 because
  the implicit `default` project asked for a per-project suite model and a
  `--repo` runner has no branch. A runner now falls back to the server-local
  model when no branch is configured; `--projects` without `branch:` still
  reports a configuration error.

## [1.3.0] - 2026-12-21

### Added

- `serve --retain-runs`, `--retain-age` and `--retain-interval` apply
  `Store.Retain` at startup and on a ticker (off by default).
- `gokata prune --workspace DIR --older-than DUR [--dry-run]` removes stale
  checkouts and build directories and keeps every mirror.
- `gokata gate` applies pass-rate, failure and flake policy to a stored run and
  exits 3 on a violation; `--json` prints the verdict.
- `?project=` on the suite/scenarios routes loads that project's model from its
  `branch`, cached by commit; the console follows the switcher and offers the
  project's branches/tags in the runs ref filter.
- `gokata import openapi --spec FILE --service NAME` scaffolds one success
  scenario per operation and reports unknown endpoints as findings (`--strict`
  exits 3).

### Changed

- `gokata_runs_total` is renamed to the gauge `gokata_runs`: retention can lower
  it. Update dashboards.
- Suite pages default to the first configured project; a project without
  `branch:` returns a configuration error for its model instead of an empty
  page, and the old server-model notice is removed.

### Fixed

- The idempotency table no longer keeps one entry per key forever; keys older
  than 24h are swept once the table grows past 1024.
- Shutdown cancels queued runs as well as live ones, so nothing stays `queued`
  until the next boot.
- A retry-context test raced a 20ms deadline and flaked under parallel load; it
  now cancels after the first request.

## [1.2.0] - 2026-12-21

### Added

- Run deadlines: `serve --run-timeout` (30m, `0` disables), a project's
  `timeout:`, and a request `timeout` capped by `--max-run-timeout` (6h).
  A fired deadline ends the run as `timed_out`.
- `POST /v1/runs/{id}/deadline` sets or extends a live run's deadline.
- `timings.json` and `GET /v1/runs/{id}/timings`: provisioning
  (fetch/worktree), building (cache hit), running (setup/execute/teardown
  derived from the report), collecting (events/report/artifacts) and the five
  slowest specs.
- `serve --concurrency` slots and per-project `max_concurrency`; with
  `--projects`, `POST /v1/runs` returns once the run is queued.
- `GET /v1/queue` (slots, running, waiting, live runs), `GET /readyz` and
  `GET /metrics` (`gokata_up`, runs by project/status, queue gauges).
- SIGTERM drains: live runs are cancelled before shutdown.
- Console journey/scenarios pages state when they render the server-local suite
  model with projects configured.

### Changed

- Stopping a suite sends SIGTERM to its process group, waits `--kill-grace`
  (10s) and then SIGKILLs; Windows ends the tree with a bounded `taskkill`.
- `--repo` and `--binary` keep the synchronous trigger; only `--projects` is
  asynchronous.

### Fixed

- Runs interrupted by a restart are marked `error` with `interrupted.txt`
  instead of staying `running` forever.
- A run that times out while collecting is persisted instead of stranded.
- A clean exit drains suite output fully; only a stopped process gets the short
  collection window.
- The Windows process-tree kill is bounded so a deadline is not delayed by a
  slow process table.

## [1.1.0] - 2026-12-20

### Added

- `gokata serve --projects FILE`: several repositories from one process, each
  with its own `repo`, `branch`, `suite_pkg` and `auth`. `--repo` remains one
  implicit project named `default`.
- Per-project git auth: `auth.ssh_key_file`, or `auth.token_file` /
  `auth.token_env` answered through `GIT_ASKPASS` (the new internal
  `gokata askpass` verb). Tokens never reach the URL, argv or the run record.
- `ref` accepts a branch, tag or commit; a named ref is always refetched and
  resolved with `--end-of-options`. A project's `branch` is the default when a
  run omits `ref`.
- `GET /v1/projects` and `GET /v1/projects/{p}/refs` (branches, tags, default).
- `project` on `POST /v1/runs`, and `project`/`ref` filters on `GET /v1/runs`,
  `/v1/runs/trend` and `/v1/runs/flakes`; trend and flakes default to a
  project's branch unless `ref` is given.
- Run identity fields `project`, `repo`, `ref` beside `sha`; the console shows
  the resolved commit and falls back to the requested ref.
- Console project switcher (`?project=` sets a cookie) and a `ref` filter.

### Changed

- The workspace is keyed by repository: `mirror/<repo>.git`,
  `checkouts/<repo>/<sha>`, `bin/<repo>/<sha>/<pkg>`. Use a fresh `--workspace`
  directory when upgrading; the store is untouched.
- Idempotency keys are namespaced by project, so the same key in two
  repositories creates two runs.

### Fixed

- SQLite dropped `project`, `repo` and `ref` on write. The columns and an
  in-place migration are shipped, with an index on `project`.
- Recorded repository URLs no longer carry userinfo or credential query
  parameters, and rotating a token no longer changes a project's cache key.

## [1.0.0] - 2026-12-20

### Added

- Frozen suite schema (`scenario.schema.json`, `suiteVersion: 1`) and REST
  `/v1` contract tests: `suite/schema_freeze_test.go`,
  `serve/contract_test.go`.
- Migration guide `docs/migration-v1.0.0.md`, this changelog and
  `docs/release-notes/v1.0.0.md`.
- `gokata-web` console built with real shadcn-templ v2 components
  (`web/components/`, `web/utils/`) and a Tailwind v4 CSS build from
  `web/assets/css/` to the embedded `web/static/app.css`.
- CI checks for generated shadcn-templ components and rebuilt console CSS.

### Changed

- Console pages use shadcn-templ `card`, `badge`, `button`, `alert`, `input`,
  `label`, `nativeselect`, `textarea`, `table`, `breadcrumb`, `empty` and
  `icon` components with a static sidebar; routes, filters, report links,
  CSRF forms, CSP and client script surface remain unchanged.
- Scenario fixture lookup documents `Scenario.Data` / `data:` as the
  supported explicit fallback (D8).
- Journey output now carries only `services` buckets and label fields;
  legacy `projects`/`envs`/`env`/`project` fields are gone.
- `gokata demo init` pins `v1.0.0`.

### Removed

- Deprecated Go aliases and constants: `suite.S`, `Scenario.Env`,
  `Scenario.Project`, `suite/labels.go` (`Auth`, `Products`, `SIT`, `Staging`,
  `Sanity`).
- Legacy environment variables `DRY_RUN`, `LIST_MODE`, `GRAPH_MODE` and
  `EVENTS_FILE`; use `GOKATA_MODE`, `GOKATA_EMIT` and `GOKATA_EVENTS_FILE`.

### Stability

- From `v1.0.0`, additive fields and routes ship in minor releases; breaking
  changes to the Go API, suite schema or REST require a major version.
- The console remains server-rendered with strict CSP (`style-src 'self';
  script-src 'self'`) and only self-hosted `/static/flow.js` and
  `/static/live.js`.
