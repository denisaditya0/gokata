# Gokata Web — server-rendered journey dashboard

The dashboard is a set of [templ](https://templ.guide) components in
`web/templ/`, rendered by `gokata serve` at `/` from the same journey
projection the JSON emits use. There is no hand-written HTML and no
client-side JavaScript: filters are query parameters and ordinary links.

## Run it

```bash
go run ./cmd/gokata serve --addr :8080 --scenarios scenarios --steps tests/steps
# open http://localhost:8080/
```

The generated Go files (`*_templ.go`) are committed. After editing a `.templ`
source, regenerate them:

```bash
templ generate
```

CI installs pinned `templ@v0.3.1118`, runs `templ generate` and fails if the
generated files are stale.

## Data

`web/journey.json` remains the machine-readable example for the dashboard's
data contract. `--emit dashboard` writes it during a scan, and CI diffs it so
a stale sample fails the build. The server-rendered page does not read that
file; it projects `suite.Model` directly through `graph.BuildJourney`.

| Source | Meaning |
|---|---|
| `scenarios[].service` | regression grouping (Describe container) |
| `scenarios[].services` | distinct services the steps touch (derived) |
| `scenarios[].journey` | `true` when it crosses more than one service |
| `scenarios[].steps` | `{endpoint, service, condition}` plus captured asserts and dataflow |
| `scenarios[].deps` | cross-step data edges `{from, to, key}` |
| `services`/`projects`/`envs` | collected label buckets for filters |
