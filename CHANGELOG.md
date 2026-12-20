# Changelog

All notable user-facing changes to Gokata. Entries from `v1.0.0` follow
Semantic Versioning on the Go module, REST `/v1` and `suiteVersion` axes.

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
