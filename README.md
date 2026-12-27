# gokata

[![CI](https://github.com/denisaditya0/gokata/actions/workflows/ci.yml/badge.svg)](https://github.com/denisaditya0/gokata/actions/workflows/ci.yml)
[![Docs](https://img.shields.io/badge/docs-denisaditya0.github.io%2Fgokata-blue)](https://denisaditya0.github.io/gokata/)

Keyword-driven API test framework for Go, built on Ginkgo.

Scenarios are data, keywords are Go, and the suite is checked **statically**
before anything runs: parse → extract → lint, no network, no execution.

**Status: v1.4.1 (configuration enhancements).** Authoring CLI, LSP, MCP tools,
history/trend, SQLite store, HTML reports, workspace-backed runs, a standalone
web console, the phase 8 client layer, the phase 9 templ console and hardened
deployment, the phase 10 schema and REST freeze, the phase 11 multi-repository
runner, and the phase 12 supervision layer (deadlines, timings, async trigger,
queue, metrics, drain). Phase 13 adds run operations: opt-in retention and
`gokata prune`, `gokata gate` quality policy, per-project suite models in the
console, and `gokata import openapi` scenario scaffolds; `v1.3.1` fixed the
console under `serve --repo`, and `v1.3.2` bounds and reuses project suite
models. `v1.3.3` hardens the static model and the HTTP client, and `v1.3.4`
regenerates the console snapshot. Phase 14 (`v1.4.0`) adds store-side paging
and counters, parallel runs through the suite's own Ginkgo CLI, prune-safe
checkout reuse, a bounded executor tail and `stderr.txt` for report-less
failures. `v1.4.1` adds named database configuration and pooling, HTTP transport
settings, service hosts, keyword kinds, `dbx/request` + `dbx/response` builders,
and kind-agnostic assertions in `validate`. From `v1.0.0`, breaking changes
require a major version; `v1.1.0`-`v1.4.1` are additive (the `gokata_runs`
metric was renamed). See [DESIGN.md](DESIGN.md) §10 and [CHANGELOG.md](CHANGELOG.md).
`@latest` resolves to `v1.4.1`.

## Install

```bash
go install github.com/denisaditya0/gokata/cmd/gokata@latest
```

## CLI

```bash
gokata suite            # scenarios/*.yml or RunScenarios Go AST -> suite model (JSON)
gokata suite --schema   # JSON Schema for scenario files (editor completion)
gokata astx             # tests/steps/**/*.go -> keywords, conditions, asserts
gokata lint             # K/E/W findings; exit 1 on errors
gokata gen              # YAML-authoritative suites only: render Go registrations
gokata run --binary ./suite.test [--mode real] [--data-env sit] [--store reports]
gokata report <runId> --format html --out report.html
gokata demo init        # scaffold a client suite that imports this module
gokata serve [--repo URL --workspace DIR] [--data-env sit] [--dev]   # REST + SSE
gokata-web --api http://127.0.0.1:8080                        # separate console
```

## Suite ownership (0.6.x)

The framework owns events by default and supplies a default fixture provider;
the client can replace the data source with its own provider:

| `gokata.yml` | Values | Meaning |
|---|---|---|
| `events.owner` | `runner` (default) / `hooks` | runner writes `suite_start`/`suite_end` and merges worker files; `hooks` keeps client-owned boundaries |
| `data.source` | `auto` (default) / `hooks` | fixtures load lazily from `tests/data/<DATA_ENV>.yaml` or `tests/data/service/*/<DATA_ENV>.yaml` only; `hooks` keeps client-loaded fixtures |
| `authoring.source` | `yaml` (default) / `go` | `yaml` reads `scenarios/*.yml` (with `gokata gen`); `go` derives the model from `RunScenarios` registrations and ships no scenario YAML |

`gokata serve --repo ./suite --dev` keeps a second build cache keyed by the
working tree, so uncommitted edits rebuild on the next trigger. `GET
/v1/source/status` reports HEAD/key/dirty and `POST /v1/source/rebuild`
prebuilds without running tests; the web console shows the same state and a
manual Rebuild button. Production stays SHA-pinned.

Fixture data is chosen by a `state.DataProvider`: the default reads
`tests/data/<DATA_ENV>.yaml` and selects in this order — `fixture` label, `data`
label, explicit data key, scenario name. Register your own provider in a suite
hook to load from a database or API. Generated scenarios carry no data key;
`Scenario.Data` remains the explicit fixture fallback.

`gokata run`/`gokata serve` accept `--data-env`; REST runs derive it from the
`run_context` label. Generated hooks keep only client concerns plus a guarded
block for direct `ginkgo` runs. The ownership switches are passed to the suite
as `GOKATA_EVENTS_OWNER` and `GOKATA_DATA_SOURCE`.

## Client config (0.8.9)

`httpx` reads client policy from `gokata.yml` too. `base_url` is an optional
fallback; `service_base_urls` maps service names to origins. For a relative
request, base URL lookup uses an explicit request service (`httpx.WithService`)
or the current step service, then `Client.BaseURLResolver`, then
`httpx.SetBaseURLResolver`, then `service_base_urls`, then `base_url`.
Absolute URLs and dry/scan stubs skip resolution; resolver errors stop the
request before sending.

Other keys: `timeout`, `retry`, `retry_base` (250ms), `retry_max_delay` (5s),
`retry_jitter` (0.2, range 0..1), `http_log` (default true), `max_body_bytes`
(default 10 MiB), `cookies` (opt-in jar), `proxy` (`http`, `https`, `socks5`,
`socks5h`; unset keeps environment proxy/`NO_PROXY`), and `tls` (`ca_file`,
`cert_file`, `key_file`, `insecure_skip_verify`; files relative to the config
file). `BASE_URL` overrides the file's global `base_url`. `httpx.Client.Sign`
remains a Go hook. See DESIGN.md §2.4.

## Editor setup

Scenario files carry a `$schema` comment pointing at the published schema, so
editors validate and complete them without running Go.

- **VS Code** — install `redhat.vscode-yaml` and add to settings:

  ```json
  "yaml.schemas": {
    "https://raw.githubusercontent.com/denisaditya0/gokata/main/scenario.schema.json": "scenarios/*.yml"
  }
  ```

- **Zed** — `gokata demo init` ships `.zed/tasks.json` with `gokata: lint suite`
  and `gokata: suite model` tasks (run with `task: spawn`). For any project, add
  the same tasks to your global `tasks.json` (`zed: open tasks`) with
  `command: "gokata lint"` / `"gokata suite"`, and put
  `gokata` on PATH (`go install github.com/denisaditya0/gokata/cmd/gokata@v1.4.1`).
  Go-authoritative suites have no scenario YAML, so schema completion does not
  apply; the lint task still lints the Go registrations.
- **JetBrains** — Settings → Languages & Frameworks → Schemas and DTDs → JSON
  Schema mappings; map the same URL to `scenarios/*.yml`.
- **Other editors** — point the YAML schema setting at that URL, or at a local
  copy: `gokata suite --schema > scenario.schema.json`.

`scenario.schema.json` is generated from the suite-model types in
`suite/schema.go`; CI regenerates it and fails on drift.

`gokata lint` output:

```
⚠ W105 Get product by ID: step 1 reads context key "token" before any step produces it
✗ E003 Search products: step 1: products/search-products has no condition "sucess";
        supported: success, no-results

errors: 1 · warnings: 1
```

## How it works

```
scenarios/*.yml ──parse──▶ suite model ──┐   (authoring.source: yaml)
RunScenarios    ──astx──▶ suite model ───┤   (authoring.source: go)
steps/**/*.go   ──astx──▶ keywords ──────┼──▶ gokata lint
gokata.yml      ──config─▶ labels/runtime ┘
```

- **Scenario** = ordered steps + labels (`{endpoint, service, condition}`).
- **Keyword** = `Execute<Endpoint>(condition)` in `tests/steps/service/<svc>/`.
  Conditions are declared once: `registry.RegisterConditions("login", "success", …)`.
- **`gokata.yml`** holds the client's own vocabulary (label namespaces, runtime
  settings). The framework ships none of it.

## Running the suite

Windows:

```bat
run-tests.bat fast service products sit
run-tests.bat list "products"
```

Any platform:

```bash
GOKATA_MODE=scan go test ./tests/scenarios     # stubbed, no network
go test ./tests/scenarios -args --ginkgo.label-filter="auth && sit"
```

`GOKATA_MODE` is `validate | scan | dry | real`; `GOKATA_EMIT` selects
artifacts (`graph,mindmap,dataflow,coverage,dashboard,events,suite`). `report[:format]` is accepted but not written by emits - reports are rendered on demand by `gokata report`, REST and MCP. The historical `DRY_RUN`/`LIST_MODE`/`GRAPH_MODE`/`EVENTS_FILE` flags were removed in `v1.0.0`; use the `GOKATA_` variables.

Scan capture writes the enriched suite model (keywords, dataflow, deps):

```bash
GOKATA_MODE=scan GOKATA_EMIT=suite,events \
  GOKATA_EVENTS_FILE=events.jsonl SUITE_OUT=suite.json \
  go test ./tests/scenarios
```

The same merge runs offline over a finished stream:

```bash
gokata suite --events events.jsonl --steps tests/steps > suite.json
```

## Layout

| Path | Contents |
|---|---|
| `suite/` | scenario model, YAML parser, JSON schema, versioned emit |
| `astx/` | static keyword extraction (`go/ast`) |
| `lint/` | K/E/W rules over the model + keywords |
| `graph/`, `graph/render/` | pure projections (journey) and their formats (mermaid, JSON) |
| `config/` | `gokata.yml` client policy: labels, runtime, base/service URLs, retry, TLS/proxy |
| `httpx/`, `validate/` | HTTP client + pure `request`/`response`; assertions via `checks` + strict JSON |
| `dsl/`, `state/`, `checks/`, `events/`, `registry/` | runtime: keyword execution, context, assertion seam, events |
| `scenarios/` | authoring YAML (this repo's reference suite) |
| `tests/` | Ginkgo suite, hooks, keyword implementations, fixtures |
| `web/` | standalone `gokata-web` TestOps console: shadcn-templ components, Tailwind v4 CSS, journey map, live SSE, project switcher, templ pages over REST |

## Stability (v1.3.0)

- **Suite schema** - `scenario.schema.json` and `suiteVersion: 1` are frozen;
  the checked-in schema is pinned by tests and regenerated with
  `gokata suite --schema`.
- **REST `/v1`** - route paths and methods are frozen and pinned by
  `serve/contract_test.go`. Additive fields and routes may ship in `v1.x`.
- **Console contract** - query parameters, report links and hook attributes
  stay compatible across `v1.x`; the console remains server-rendered with only
  `/static/flow.js` and `/static/live.js` as client scripts.
- **SemVer** - breaking changes to the Go API, suite schema or REST require a
  major version (`v2.0.0`, or `/v2` for REST alone; `suiteVersion` has its own
  counter).

## Docs

- [Docs site](https://denisaditya0.github.io/gokata/) - landing page and live coverage report
- [DESIGN.md](DESIGN.md) - the contract: vocabulary, suite model, run lifecycle, phases
- [CHANGELOG.md](CHANGELOG.md) - user-facing release history
- [docs/migration-v1.0.0.md](docs/migration-v1.0.0.md) - upgrading from `0.9.x`
- [docs/release-notes/](docs/release-notes/) - per-release highlights
- [AGENTS.md](AGENTS.md) - code style and working agreement for contributors
- [docs/handoffs/](docs/handoffs/) - per-release handoff notes
- [SECURITY.md](SECURITY.md) - disclosure and redaction scope

## License

MIT — see [LICENSE](LICENSE).
