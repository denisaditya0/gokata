# gokata

[![CI](https://github.com/denisaditya0/gokata/actions/workflows/ci.yml/badge.svg)](https://github.com/denisaditya0/gokata/actions/workflows/ci.yml)
[![Docs](https://img.shields.io/badge/docs-denisaditya0.github.io%2Fgokata-blue)](https://denisaditya0.github.io/gokata/)

Keyword-driven API test framework for Go, built on Ginkgo.

Gokata turns Ginkgo into a product: scenarios stay readable as data, keywords stay real Go, and the suite becomes something you can lint, generate, run, visualize, and operate as a system.

## Why gokata

- **Scenarios are data.** YAML or Go-authored steps read like test intent, not framework plumbing.
- **Keywords are Go.** Keep the full power of Go and Ginkgo where behavior belongs.
- **Static before runtime.** Parse, extract, and lint the suite with no network and no execution.
- **One model, many surfaces.** The same suite model drives CLI, editor tooling, reports, REST, MCP, and the web console.
- **Operations included.** Run history, trends, flake views, HTML/JUnit/Markdown/JSON reports, retention, and quality gates.
- **Client-owned.** Labels, data, transport, and service policy come from config and hooks, not hard-coded company vocabulary.

## What it gives you

| Surface | What you get |
|---|---|
| **CLI** | `suite`, `astx`, `lint`, `gen`, `run`, `report`, `gate`, `import openapi`, `serve`, `prune` |
| **Editor** | JSON schema for scenario YAML, lint output, and LSP support |
| **Agent / automation** | MCP tools for listing steps, validating, dry-running, triggering runs, and reading reports/flakes |
| **Web console** | Suite model, coverage/journey views, run history, live SSE timeline, and report links |
| **Runtime** | Workspace-backed runs, per-project repos/refs, deadlines, queueing, metrics, and drain |

## Quick start

Install:

```bash
go install github.com/denisaditya0/gokata/cmd/gokata@latest
```

Scaffold a starter suite:

```bash
gokata demo init
```

Inspect the suite model and lint it:

```bash
gokata suite
gokata lint
```

Run and render a report:

```bash
gokata run --binary ./suite.test --store reports
gokata report <runId> --format html --out report.html
```

Serve the API and open the console:

```bash
gokata serve --repo . --workspace .gokata
gokata-web --api http://127.0.0.1:8080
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
- **Config** = the client's own labels, runtime, data, and transport policy.

## Configure what matters

`gokata.yml` is the neutrality valve: the framework reads it, but it does not hard-code your organization.

```yaml
suite: checkout-suite
base_url: https://api.example.com
service_base_urls:
  auth: https://auth.example.com

database:
  billing:
    driver: postgres
    dsn: ${BILLING_DSN}
    max_open_conns: 10

http_transport:
  max_idle_conns: 100
  idle_conn_timeout: 90s

service_hosts:
  - name: billing-api
    base_url: https://billing-primary.example.com
    priority: 1
  - name: billing-api
    base_url: https://billing-backup.example.com
    priority: 2

labels:
  stage: {enum: [sit, staging, sanity]}
```

Database connections, HTTP transport, service hosts, and keyword kinds are opt-in and additive. Clients can also register their own config/data providers and service step kinds.

## Built for real suites

- **Authoring modes:** YAML with `gokata gen`, or Go-authored `RunScenarios` with no scenario YAML.
- **Run modes:** `validate`, `scan`, `dry`, `real`; emits include graph, mindmap, dataflow, coverage, dashboard, events, and suite model.
- **Reports:** JSON, JUnit, Markdown, HTML.
- **Execution:** local binary runs, workspace-backed repo runs, parallel suite runs, deadlines, and queue supervision.
- **Quality:** lint rules, gate policies, trend/flake views, and OpenAPI scenario scaffolds.

## Editor setup

Scenario files carry a `$schema` comment pointing at the published schema, so editors validate and complete them without running Go.

- **VS Code** — install `redhat.vscode-yaml` and add to settings:

  ```json
  "yaml.schemas": {
    "https://raw.githubusercontent.com/denisaditya0/gokata/main/scenario.schema.json": "scenarios/*.yml"
  }
  ```

- **Zed** — `gokata demo init` ships `.zed/tasks.json` with `gokata: lint suite` and `gokata: suite model` tasks (run with `task: spawn`). For any project, add the same tasks to your global `tasks.json` (`zed: open tasks`) with `command: "gokata lint"` / `"gokata suite"`.
- **JetBrains** — Settings → Languages & Frameworks → Schemas and DTDs → JSON Schema mappings; map the same URL to `scenarios/*.yml`.
- **Other editors** — point the YAML schema setting at that URL, or at a local copy: `gokata suite --schema > scenario.schema.json`.

## Layout

| Path | Contents |
|---|---|
| `suite/` | scenario model, YAML parser, JSON schema, versioned emit |
| `astx/` | static keyword extraction (`go/ast`) |
| `lint/` | K/E/W rules over the model + keywords |
| `graph/`, `graph/render/` | pure projections (journey, dataflow, coverage) and their formats |
| `config/` | `gokata.yml` client policy: labels, runtime, base/service URLs, retry, TLS/proxy |
| `httpx/`, `validate/` | HTTP client + pure `request`/`response`; assertions via `checks` |
| `dbx/` | named SQL connections, pure `request`/`response`, and typed execution result |
| `dsl/`, `state/`, `checks/`, `events/`, `registry/` | runtime: keyword execution, context, assertion seam, events |
| `serve/`, `store/`, `runner/`, `workspace/` | run lifecycle, persistence, workspace execution, REST/SSE |
| `web/` | standalone `gokata-web` console |
| `scenarios/`, `tests/` | reference suite in this repository |

## Docs

- [Docs site](https://denisaditya0.github.io/gokata/) - landing page and live coverage report
- [docs/gokata-yml/](docs/gokata-yml/) - generated `gokata.yml` reference (quick, complete, examples)
- [DESIGN.md](DESIGN.md) - the contract: vocabulary, suite model, run lifecycle, decisions
- [CHANGELOG.md](CHANGELOG.md) - user-facing release history
- [docs/release-notes/](docs/release-notes/) - per-release highlights
- [AGENTS.md](AGENTS.md) - code style and working agreement for contributors
- [docs/handoffs/](docs/handoffs/) - per-release handoff notes
- [SECURITY.md](SECURITY.md) - disclosure and redaction scope

## License

MIT — see [LICENSE](LICENSE).
