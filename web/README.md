# Gokata Web — Journey Dashboard

A single-file, zero-build interactive dashboard for exploring the test graph:
flows, filters (service / project / env), and per-scenario step detail.

## How it works

1. **Scan the suite** (no execution; HTTP is stubbed, validators record):

   ```bat
   set GOKATA_MODE=scan
   set GOKATA_EMIT=graph,events
   set GOKATA_EVENTS_FILE=events.jsonl
   go test ./tests/scenarios -run TestFeatures
   ```

   This writes `tests/scenarios/journey.json` - the graph **plus the
   validations each step performs and the context data flow** - and
   `journey.mmd`.

   > `GRAPH_MODE=true` + `DRY_RUN=true` + `EVENTS_FILE` still work as aliases.
   > Use `go test` with `GOKATA_MODE=scan`, **not** `ginkgo run --dry-run`:
   > Ginkgo's own `--dry-run` skips `It` bodies entirely, so the validators
   > never run and nothing gets captured.

2. **Stage the data + open the dashboard:**

   ```bat
   cd web
   copy ..\tests\scenarios\journey.json .\journey.json
   start index.html
   ```

   Opening `index.html` fetches `./journey.json` (or uses
   `window.__GOKATA__` if a bundler injected it).

> Browsers block `fetch()` of local files from `file://`. If the dashboard
> shows "could not load", run a tiny static server instead:
>
> ```bat
> cd web
> python -m http.server 8080
> :: then open http://localhost:8080
> ```

## What you get

- **Flow graph** (Katalon-style node-link): scenario entry nodes on the left,
  steps laid out in columns by path depth. Cross-service hops are **dashed red**.
- **Filter chips** for `service`, `project` (Jira key), and `env` — combinable.
  Non-matching parts of the graph dim out.
- **Click a scenario node** → drawer with classification, steps, and each
  step's **validations**, e.g.

  ```json
  { "endpoint": "get-product", "service": "products", "condition": "success",
    "asserts": [ { "kind": "status", "expected": 200 },
                 { "kind": "not-empty", "path": "title" } ],
    "requires": ["token"], "produces": ["product_title"] }
  ```

  The drawer also shows each step's **context** (`uses` / `sets` keys that
  flow between steps) and a **Data flow** section with the cross-step edges,
  e.g. `login ──token──▶ get-product`.

- **Click a step node** → drawer listing every scenario that traverses it.

## Files

| File | Role |
|---|---|
| `index.html` | shell: filters, legend, drawer, bootstraps the graph |
| `graph.js` | dependency-free SVG renderer + layered layout |
| `journey.json` | scan export (staged from `core/tests/scenarios/`) |

## Data model

The dashboard reads `journey.json`, produced by the graph projection
(`graph.BuildJourney`) during a scan via `tests/scenarios/graph_test.go`:

| Field | Meaning |
|---|---|
| `scenarios[].service` | regression grouping (Describe container) |
| `scenarios[].services` | distinct services the steps touch (derived) |
| `scenarios[].journey` | `true` when it crosses >1 service |
| `scenarios[].project` | Jira ticket key |
| `scenarios[].env` | sit / staging / sanity |
| `scenarios[].steps` | the actual `{endpoint, service, condition}` steps |
| `scenarios[].steps[].asserts` | validations the step performs (kind/path/expected/desc); branch-specific |
| `scenarios[].steps[].requires` | context keys the step reads (captured from `TestContext.Get`) |
| `scenarios[].steps[].produces` | context keys the step writes (captured from `TestContext.Set`) |
| `scenarios[].deps` | cross-step data edges `{from, to, key}` |
| `services`/`projects`/`envs` | collected label buckets for filters |
| `nodes` / `edges` | the flow graph (for future graph rendering) |

### How assertions are captured

Validators route through a swappable `support.Checker`:

- **real run** → `RealChecker` → real Gomega assert (failures fail the spec)
- **scan/dry run** → `DryChecker` → records + emits, never asserts

So a scan executes the step code (capturing the full validation surface)
while the HTTP layer returns a stub and nothing fails. No mode branch appears
in the validators — the mode is chosen once via `checks.InitMode()`.
