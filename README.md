# gokata

Keyword-driven API test framework for Go, built on Ginkgo.

Scenarios are data, keywords are Go, and the suite is checked **statically**
before anything runs: parse → extract → lint, no network, no execution.

**Status: v0.6.0-rc.19 (phase 6, held).** Authoring CLI, LSP, MCP tools,
history/trend, SQLite store, HTML reports, workspace-backed runs, a standalone
web console, runner-owned events and client-owned fixtures ship as pre-releases. Phase 6 adds
real-Ginkgo report compatibility, `gokata demo init`, `gokata gen` (YAML →
Ginkgo registrations), `gokata run`/`report` and `gokata-web` —
see [DESIGN.md](DESIGN.md) §10. The plain `v0.6.0` tag is held pending the final
consolidated review and explicit approval. Once tagged, `@latest` resolves to
`v0.6.0`; until then it resolves to `v0.5.0`.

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
`Scenario.Data` remains a deprecated fallback.

`gokata run`/`gokata serve` accept `--data-env`; REST runs derive it from the
`run_context` label. Generated hooks keep only client concerns plus a guarded
block for direct `ginkgo` runs. The ownership switches are passed to the suite
as `GOKATA_EVENTS_OWNER` and `GOKATA_DATA_SOURCE`.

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
  `gokata` on PATH (`go install github.com/denisaditya0/gokata/cmd/gokata@v0.6.0-rc.19`
  until the plain `v0.6.0` tag exists).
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
artifacts (`graph,mindmap,dataflow,coverage,dashboard,events,suite,report[:format]`). The previous `DRY_RUN`/`LIST_MODE`/
`GRAPH_MODE` flags remain as aliases for one release.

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
| `config/` | `gokata.yml`: label namespaces, runtime settings |
| `dsl/`, `state/`, `checks/`, `httpx/`, `events/`, `registry/` | runtime: keyword execution, context, assertions, HTTP, events |
| `scenarios/` | authoring YAML (this repo's reference suite) |
| `tests/` | Ginkgo suite, hooks, keyword implementations, fixtures |
| `web/` | standalone `gokata-web` TestOps console: templ pages + CSS over REST |

## Docs

- [DESIGN.md](DESIGN.md) — the contract: vocabulary, suite model, run lifecycle, phases
- [AGENTS.md](AGENTS.md) — code style and working agreement for contributors
- [docs/handoffs/](docs/handoffs/) — per-release handoff notes
- [SECURITY.md](SECURITY.md) — disclosure and redaction scope

## License

MIT — see [LICENSE](LICENSE).
