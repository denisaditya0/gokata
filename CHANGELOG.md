# Changelog

All notable user-facing changes to Gokata. Entries from `v1.0.0` follow
Semantic Versioning on the Go module, REST `/v1` and `suiteVersion` axes.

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
