# Migrating to `gokata` v1.0.0

`v1.0.0` freezes three contracts: the scenario YAML schema (`suiteVersion: 1`),
the REST `/v1` surface, and the `gokata-web` console query/hook contract. It
also removes aliases and legacy names that were kept during `0.x`.

## 1. Update the module pin

```bash
go get github.com/denisaditya0/gokata@v1.0.0
go mod tidy
```

For a fresh suite, `gokata demo init` pins `v1.0.0`.

## 2. Replace removed Go aliases

| Removed in 1.0.0 | Replacement |
|---|---|
| `suite.S` (type alias) | `suite.Scenario` |
| `suite.Auth`, `suite.Products`, `suite.SIT`, `suite.Staging`, `suite.Sanity` | plain label strings or values from `gokata.yml` label namespaces |
| `Scenario.Env` | `Scenario.Labels["stage"]` (or your own namespace) |
| `Scenario.Project` | `Scenario.Labels["ticket"]` (or your own namespace) |

Go-authoritative suites declare namespaces in `gokata.yml`:

```yaml
labels:
  stage:  {enum: [sit, staging]}
  ticket: {pattern: "^[A-Z][A-Z0-9]+-\\d+$"}
```

Then move the old fields into `Labels`:

```go
// before (0.9.x)
suite.Scenario{
    Name:    "Login with valid credentials",
    Env:     []string{"sit", "staging"},
    Project: []string{"PROJ-123"},
    Steps:   []suite.Step{{Endpoint: "login", Service: "auth", Condition: "success"}},
}

// after (1.0.0)
suite.Scenario{
    Name: "Login with valid credentials",
    Labels: map[string][]string{
        "stage":  {"sit", "staging"},
        "ticket": {"PROJ-123"},
    },
    Steps: []suite.Step{{Endpoint: "login", Service: "auth", Condition: "success"}},
}
```

YAML scenario files already use `labels:`; no schema field was added in 1.0.0.
`data:` remains the explicit fixture fallback in the lookup order (`fixture`
label, `data` label, explicit `data:` key, scenario name).

## 3. Update journey consumers

`GET /v1/suite/journey` and the `graph` package no longer emit legacy runtime
fields:

| Removed | Replacement |
|---|---|
| `journey.projects`, `journey.envs` | `journey.services`, `scenarios[].labels`, `scenarios[].labelGroups` |
| `scenarios[].env`, `scenarios[].project` | `scenarios[].labels`, `scenarios[].labelGroups` |

The console renders labels from `scenarios[].labelGroups` and filters through
the namespaces declared in `gokata.yml`.

## 4. Replace legacy environment flags

Only the `GOKATA_`-prefixed variables are read now:

| Removed | Replacement |
|---|---|
| `DRY_RUN=true` | `GOKATA_MODE=scan` (or `dry`) |
| `LIST_MODE=true` | `GOKATA_MODE=validate` |
| `GRAPH_MODE=true` | `GOKATA_MODE=scan GOKATA_EMIT=graph,mindmap` |
| `EVENTS_FILE=path` | `GOKATA_EVENTS_FILE=path` |

The runner passes only `GOKATA_EVENTS_FILE` to suite subprocesses.

## 5. REST API and schema stability

- Routes live under `/v1`; `/healthz` is the only unversioned API route. Legacy
  unversioned paths such as `/suite`, `/runs` and `/scenarios` return `404`.
- `gokata suite --schema` output is checked in as `scenario.schema.json` and
  pinned by `suite/schema_freeze_test.go`. Route shapes and methods are pinned
  by `serve/contract_test.go`.
- Within `v1.x`, additive JSON fields and new routes are allowed. Removing or
  changing existing fields, paths or methods requires a major version
  (`v2.0.0`, or `/v2` for REST alone; `suiteVersion` has its own counter).

## 6. Web console

The console keeps its routes, query parameters, report links, CSRF-protected
POST forms, CSP (`style-src 'self'; script-src 'self'`) and self-hosted scripts
(`/static/flow.js`, `/static/live.js`). Pages now render real shadcn-templ v2
components; `web/static/app.css` is built from `web/assets/css/globals.css`
with Tailwind v4 and committed for embedding. See `web/README.md` for
regenerating templates and CSS.

## Verification after upgrading

```bash
gokata suite --schema > /dev/null
gokata lint
go test ./...
```

If you consume the console or REST from another tool, compare against the
frozen `/v1` routes in `serve/contract_test.go` and the journey fields in
`graph/journey.go`.
