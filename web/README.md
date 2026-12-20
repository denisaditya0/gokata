# Gokata Web — standalone TestOps-style console

`gokata-web` is a separate binary. It reads and writes only through the
`gokata serve` REST API; it holds no store, config or suite model of its own.

```bash
go run ./cmd/gokata serve --addr 127.0.0.1:8080 --scenarios scenarios --steps tests/steps
# Go-authoritative suites need no --scenarios directory: authoring.source: go
go run ./cmd/gokata-web --addr 127.0.0.1:8081 --api http://127.0.0.1:8080
# open http://localhost:8081/
```

`--api` must be an absolute http(s) origin without a path, query or credentials.
The browser's `Authorization` header is forwarded to the API; nothing is cached
or stored in the web process. A reverse proxy may provide auth instead.

## Pages

| Route | REST source |
|---|---|
| `/` | `GET /v1/suite/journey`, `GET /v1/suite/coverage`, `GET /v1/source/status` (dev mode only) |
| `/runs` | `GET /v1/runs` with status/label/limit/offset filters |
| `/runs/{id}` | `GET /v1/runs/{id}` and `GET /v1/runs/{id}/history` |
| `/runs/{id}/events` | `GET /v1/runs/{id}/events` SSE proxy (live event timeline) |
| `/runs/{id}/report` | `GET /v1/runs/{id}/report?format=` (html/json/junit/markdown) |
| `/trend` | `GET /v1/runs/trend` |
| `/flakes` | `GET /v1/runs/flakes` |
| `/scenarios` | `GET /v1/scenarios` |
| `/scenarios/author` | `POST /v1/scenarios` (scenario write-back) |
| `POST /source/rebuild` | `POST /v1/source/rebuild` (dev mode only; prebuild, no tests) |

The two UI mutations are scenario write-back (YAML-authoritative suites only;
Go-authoritative suites reject it) and the dev rebuild; the latter prebuilds a
binary and does not run tests. There is no run trigger, cancel or
delete in the web console. Cancel and delete
are REST routes only; triggering is available through `gokata run`, REST and MCP
`trigger_run`. The report is proxied unchanged, so client report templates still
apply.

## Rendering

Pages are [templ](https://templ.guide) components in `web/templ/` rendered on
the server with [shadcn-templ](https://shadcn-templ.com) components copied into
`web/components/` (`alert`, `badge`, `breadcrumb`, `button`, `card`, `empty`,
`icon`, `input`, `label`, `nativeselect`, `separator`, `table`, `textarea`) and
`utils.CN` in `web/utils/`. The console uses a static sidebar shell so the
interactive shadcn sidebar JavaScript bundles are not loaded. Styles live in
`web/assets/css/globals.css` plus console-specific `console.css`; Tailwind v4
compiles them to the embedded `web/static/app.css`. No external fonts, CSS or
script assets are loaded at runtime.

Filters are query parameters and ordinary links. The only client script is the
embedded `/static/live.js`, loaded on non-terminal run pages to replay and
follow the API's SSE stream through the same-origin proxy `/runs/{id}/events`;
it stops when the stream closes and never triggers a run. Templ pages set a
strict CSP allowing only self-hosted styles, script and connect for that
stream, and every response carries no-sniff, deny-frame and no-referrer headers.
Console POST forms (`/scenarios/author` and `/source/rebuild`) include a
per-process CSRF token checked alongside the same-origin guard. `GET /healthz`
returns `ok` without touching the API for container healthchecks. The SSE proxy
caps concurrent streams at 16 and cancels its upstream request after 5 minutes
without upstream bytes.

The journey page is a dark coverage-gap map: flows are scenarios, service
columns are ordered from the suite's cross-service transitions (SCC-aware),
and weighted bars/bands show how many flows share each step or hop. The left
panel lists suite-only gaps from `GET /v1/suite/coverage` (unreferenced
conditions, unused keywords, unconsumed context keys, steps without static
assertions). Dropdowns filter by service and client label namespaces; the SVG
canvas supports pan/zoom (`/static/flow.js`) and clicking a step opens an
overlay dialog with its flows and full routes. Backward hops keep their real
direction in slot stacking, are drawn with a subtle violet style, and long
ones route through the top margin. No production-traffic claims.

The generated Go files (`*_templ.go`) are committed. After editing a `.templ`
source, regenerate them:

```bash
templ generate
```

After changing classes in templates, components or `assets/css/`, rebuild the
embedded stylesheet:

```bash
cd web
npm ci
npm run css
```

CI installs pinned `templ@v0.3.1118`, runs `templ generate` and fails if the
generated files are stale; it also rebuilds `web/static/app.css` and fails on
drift. To add another shadcn-templ component (from repo root):

```bash
go run github.com/axadrn/shadcn-templ/v2/cmd/shadcn-templ@v2.0.3 add <name> --cwd web
```

## Data

`web/journey.json` remains the machine-readable example for the dashboard's
data contract. `GOKATA_EMIT=dashboard` writes it during a scan, and CI diffs it so a
stale sample fails the build. The web app does not read that file; it consumes
`GET /v1/suite/journey`, a pure projection of `suite.Model`.

| Source | Meaning |
|---|---|
| `scenarios[].service` | regression grouping (Describe container) |
| `scenarios[].services` | distinct services the steps touch (derived) |
| `scenarios[].journey` | `true` when it crosses more than one service |
| `scenarios[].steps` | `{endpoint, service, condition}` plus captured asserts and dataflow |
| `scenarios[].labelGroups` | client label namespaces, used for dashboard filters |
| `scenarios[].deps` | cross-step data edges `{from, to, key}` |
| `services` | derived from scenario services |
