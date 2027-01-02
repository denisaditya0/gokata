# Gokata — Design Contract

> Status: **`v1.4.7` review fixes: provider config merge, service host
> failover by priority, per-host timeouts, transport defaults, and gate filter
> reporting; additive on the `v1.0.0` freeze and the `v1.1.0`–`v1.4.6`
> additions.** Suite schema (`suiteVersion: 1`), REST `/v1` and the console pagination/filter
> contract are stable; breaking changes now require a major version (D13). See
> `docs/migration-v1.0.0.md` and `docs/release-notes/` (v1.3.0 through v1.4.1;
> later releases are summarized in `CHANGELOG.md`).
> Settled decisions are in [§11 Decisions](#11-decisions--all-closed); deferred items are listed there.

Gokata is a **keyword-driven test product wrapped around Ginkgo**: the test
authoring model (scenario = data), a static analysis layer (suite model + validation),
an execution layer (modes + runner lifecycle), and a visualization layer
(graph, mind map, live run console) — all served through one canonical
intermediate representation.

```
 suite repo (YAML + Go keywords)
        │
        ▼
   ┌───────────┐   validate    ┌──────────────────────────────┐
   │  parse     │─────────────▶│  suite (source of truth)     │
   └───────────┘               └──────────┬───────────────────┘
                                          │
        ┌───────────────┬─────────────────┼──────────────────┬──────────────┐
        ▼               ▼                 ▼                  ▼              ▼
   gokata lint      GOKATA_EMIT       gokata run         REST /v1       MCP tools
   (IDE linter)     (mind map,        (subprocess        (web app,      (agent
                     graph, asserts)   executor)          CI, IDE)       authoring)

   gokata report renders stored runs (json/junit/markdown/html, D12).
```

**Rule of thumb:** every feature must be expressible as *a function of the suite model*
or *a consumer of the event stream*. If it needs a third mechanism, the design
is wrong.

**Neutrality principle:** Gokata ships with **zero company knowledge**. It
knows *services* (structural — they own keywords) and *conditions* (keyword
branches), and nothing else about how any one organization thinks. That a
pipeline has stages called `sit/staging/sanity`, that a ticket looks like
`PROJ-123`, that teams exist — all of that is **client configuration** (§2.4):
declarative, linter-validated, swappable per client without touching the
framework. Every value of that kind appearing in this document is an
*illustrative example*, marked as such.

---

## 1. Glossary (one word, one meaning — never blur these)

| Term | Definition | Current code |
|---|---|---|
| **Keyword** | A step *implementation* — the verb. `ExecuteLogin(condition)` | `ExecuteXxx` method |
| **Step** | A keyword *invocation* inside a scenario: `{endpoint, service, condition}` | `suite.Step` |
| **Scenario** | Ordered steps + labels. The unit of reporting and filtering | `suite.S` → renamed `Scenario` in phase 1 (D7) |
| **Suite** | A test repo: keywords + scenarios + data + config | `core/tests/` |
| **Suite model** | Parsed, validated, canonical JSON form of a suite | `GraphModel` (partial) |
| **Registry** | Map `service → endpoint → conditions[]` discovered from Go keywords | `serviceCache` |
| **Mode** | *What the engine does* — one of `validate / scan / dry / real` | `DRY_RUN`, `GRAPH_MODE`, `LIST_MODE` |
| **Emit** | *What artifacts are produced* — orthogonal to mode: `graph, mindmap, dataflow, coverage, dashboard, events, suite, report` | `GRAPH_OUT`, `GRAPH_JSON` |
| **Run** | One execution instance `(ref, mode, filter, data-context)` with a run ID | `run-tests.bat` invocation |
| **Workspace** | Suite checked out at a specific commit SHA | `workspace.Workspace` (0.6.11) |
| **Executor** | Component that spawns and supervises the suite subprocess | ginkgo CLI / `test.exe` |
| **Label** | A namespaced filter token declared in client config (§2.4); the framework reserves only `service` | `suite.LabelsFor` |
| **Namespace** | A client-declared label axis (`stage`, `ticket`, `tier`, …) validated in `gokata.yml` | `labels.go` constants |
| **Journey** | A scenario crossing >1 service boundary | `suite.IsJourney` |

Forbidden shorthand:
- ❌ "dry run" used for both a *mode* and a *phase* → mode is `scan`/`dry`, phases are run states.
- ❌ "test" for a scenario → a **Run** executes many **Scenarios**, each containing **Steps**.

### 1.1 Naming conventions

**Package names** (Go idiom: short, lowercase, singular):

| Rule | Examples |
|---|---|
| A **product concept** names its package as a plain noun | `suite`, `registry`, `dsl`, `graph`, `store`, `runner`, `checks` |
| **`x` suffix = wrapping/extending a stdlib or third-party API** (policy around someone else's package) | `httpx` (wraps `net/http`), `astx` (wraps `go/ast`) |
| ⚠️ ~~`ctx`~~ → **`state`** (decided D7): collided with Go's universal `ctx = context.Context` idiom; keyword code would have read `ctx.Ctx()` | phase-1 rename: `state.Ctx().Get("token")` — free in the same window as `S`→`Scenario` |

**Identifiers** — two casing worlds, split by where the name lives:

| Lives in… | Convention | Examples |
|---|---|---|
| **Data** (endpoints, conditions, fixture keys, file names) | **kebab-case** — because `toPascalCase` maps it onto Go identifiers | `get-product` → `ExecuteGetProduct`, `invalid-credentials`, `e2e-login`, `products.yml` |
| **Config / wire** (config keys, env vars, events) | **snake_case**, env vars `SCREAMING_SNAKE`, framework vars `GOKATA_`-prefixed | `base_url`, `run_context`, `GOKATA_EVENTS_FILE` |
| **Go code** | Pascal exported, verb-first | `ExecuteGetProduct`, `RegisterConditions`, `RunScenarios` |
| **Scenario display names** | free prose, sentence case (human-facing, never parsed) | `E2E: Login then get product` |
| **Label namespaces** | lowercase single word, client-declared | `stage`, `ticket`, `tier` |
| **Lint codes** | letter + 3 digits | `E003`, `K006`, `W103` |
| **Check kinds / event types** | short noun / snake_case noun | `status`, `jmespath`, `gt` · `scenario_start`, `assertion` |
| **CLI verbs** | one lowercase word = one command; mode verbs and tooling verbs coexist | `lint · gen · astx · suite · run · report · serve · demo · version` |

**Cross-cutting:**
1. kebab-case everywhere a name is *data*, snake_case everywhere a name is
   *wire* — never mix within a world.
2. No company vocabulary in any name (D9): `stage` in these tables is an
   *example*, not the framework's word.
3. New names get added here first — the Katalon template's hard-coded
   lowercase/verb rules were exactly this, just enforced at runtime instead of
   review time.
4. The nouns (run vs runner, fixture vs data, check vs assert), the frozen wire
   names and the v2 rename list live in
   [docs/vocabulary.md](docs/vocabulary.md). Check it before naming anything
   new.

---

## 2. Repository layout

### 2.1 Framework repo (standalone, versioned, imported by suites)

```
gokata/
├── DESIGN.md                  # this file
│
│   ══ CORE — pure: no I/O, no network, no Ginkgo, no globals ══
├── suite/                        # Suite-model types, YAML→suite parser, JSON schema   ← prototype step 1
├── codegen/                   # pure YAML → Ginkgo registration renderer (0.6.18)
├── astx/                      # static extraction (go/ast): conditions, dataflow keys,
│                              #   source positions, convention lints (D11)
├── registry/                  # keyword/label sets + K/E validation passes
├── dsl/                       # Hit().FromService().WithCondition(), Step/S
├── state/                     # TestContext (state.Ctx), fixtures
├── secrets/                   # ${VAR} interpolation: env / mounted-file providers
├── config/                    # gokata.yml client policy: labels, runtime, base URLs, retry, TLS/proxy
├── httpx/                     # client, base URL resolution, retry, logging, redaction (0.8.3, 0.8.9)
│   ├── request/              # pure request builder (0.8.1)
│   └── response/             # pure response value: Decode, JMESPath Query (0.8.2)
├── dbx/                       # named SQL connections, Execute (v1.4.1)
│   ├── request/              # pure statement builder: positional/named args, rows/exec mode
│   └── response/             # pure result value: typed column access, Decode/DecodeAll
├── validate/                  # response assertions: Gomega via checks + strict JSON Schema (0.8.7)
├── checks/                    # Validator + Checker strategy (Real/Dry) ← existing port precedent
├── events/                    # NDJSON event stream (the EventSink port's default impl)
├── graph/                     # pure suite-model projections: journey, mindmap, dataflow, coverage
│   └── render/                # shipped: mermaid, mindmap/markmap, JSON, dataflow, coverage
├── trend/                     # pure run-history projections: pass-rate buckets, flakes
│
│   ══ RUNNER — lifecycle & execution (phase 3) ══
├── runner/                    # RunScenarios → Ginkgo bridge + run state machine (§5.1)
├── executor/                  # spawn compiled suite binary   [port: Executor]
├── workspace/                 # git fetch/worktree + per-SHA build cache; --dev adds a working-tree key
│
│   ══ STORE — persistence  [port: Store] ══
├── store/                     # fs default; sqlite backend in store/sqlite (0.7.2); s3/postgres later (D4)
│
│   ══ ADAPTERS — thin, depend inward ══
├── serve/                     # REST API + SSE — stateless, all state via Store
├── web/                       # standalone console: shadcn-templ components + Tailwind v4 CSS, journey map, live SSE, project switcher
├── lsp/                       # LSP wire + static keyword index (thin, depend inward)
├── mcp/                       # MCP tools for agentic authoring (stdio)
├── cmd/gokata/                # CLI: lint | gen | astx | suite | run | report | serve | demo | version
├── cmd/gokata-web/            # web console binary: --api, --addr (0.6.12)
├── cmd/gokata-ls/             # LSP binary: completion + go-to-keyword
├── cmd/gokata-mcp/            # MCP binary: authoring tools over stdio
├── deploy/                    # compose stack: runner + web, healthchecks, least privilege (0.6.13, 0.9.3)
├── testdata/container-suite/  # dependency-free SHA-build fixture for smoke
├── testdata/complex-suite/    # multi-service fixture for the coverage-gap journey map (0.7.7)
└── scripts/                   # container smoke script
```

### 2.2 Suite repo (what your team writes)

```
my-suite/
├── gokata.yml                 # CLIENT CONFIG: base_url, timeouts, retry, label namespaces (§2.4)
├── scenarios/                 # ← YAML-authoritative suites only; absent in go mode
│   ├── auth.yml
│   └── products.yml
├── tests/steps/service/       # ← Tier 2: keyword implementations (the only Go written)
│   ├── auth/{init.go,login.go}
│   └── products/{init.go,get_product.go}
├── tests/data/<env>.yaml      # ← Tier 3a: non-secret fixtures, ${VAR} placeholders
├── tests/scenarios/generated_test.go  # ← YAML mode: generated by gokata gen; go mode: source, edit directly
└── .gitignore                 # ignores *.secrets.yaml, local overrides
```

**Fixture reality (0.6.21):** the default provider confines fixtures to the suite tree:
`tests/data/<DATA_ENV>.yaml` takes precedence, otherwise sorted
`tests/data/service/*/<DATA_ENV>.yaml` files are merged. External data file
paths are not honoured. `DATA_MODE`/`DATA_NAME` are not read.
`state.DataProvider` is the data seam: the default YAML provider selects a
block by `fixture` label, `data` label, explicit `data:` key, then scenario
name; a client hook can register a provider backed by a database or API.
Generated scenarios carry no data key; `Scenario.Data` stays as the explicit
fixture fallback (D8).
`gokata.yml: authoring.source` selects the model source: `yaml` (default for
existing suites) parses `scenarios/*.yml` and `gokata gen` emits
`tests/scenarios/generated_test.go`; `go` derives the model from `RunScenarios`
registrations and ships no `scenarios/*.yml`. Ginkgo runs the Go file either way.
Generated reports,
events and stores belong under `reports/` and are gitignored.

**Tier rule (secrets):** scenario files never contain values; data files may
contain non-sensitive literals; anything credential-shaped is `${VAR}` and is
supplied by the runner from the environment / secret store at execution time.

### 2.3 Monorepo now → split at phase 3 (decided D3)

Phases 0–2 (prototype, lint, scan) live in **one repo** so suite-model schema changes
stay atomic. The split happens when the runner lands, because the runner needs
a clone boundary anyway. Three rules keep that split cheap:

1. **Freeze import paths from day 1** — `github.com/<org>/gokata/suite`,
   `/astx`, `/registry`, `/dsl`, `/state`, `/httpx`, `/checks`, `/graph`,
   `/graph/render`, `/runner`, `/executor`, `/workspace`, `/store`, `/serve`.
   After the split these paths must not change; the operation is
   `git filter-repo` over the directories + one new `go.mod`. Zero code edits.
2. **Ship `examples/reference-suite/`** in the framework repo permanently and
   run it in CI — living documentation that cannot drift. *While monorepo:* the
   repo's own `scenarios/` + `tests/` are that suite (CI dogfoods them every
   push); they move under `examples/` at the phase-3 split.
3. **Tag milestones by hand** (`v0.1.0` = phase 1, `v0.2.0` = phase 2, …;
   `v1.0.0` = schema freeze, now shipped). From `v1.0.0` strict SemVer applies.
   Merges are untagged — pin commits with Go pseudo-versions until suite repos
   exist (phase 3).

Suite repos (one per team, created at phase 3) contain only `scenarios/`,
`steps/`, `data/`, `gokata.yml` — and `require github.com/<org>/gokata vX`.

### 2.4 `gokata.yml` — client configuration (the neutrality valve)

Everything organization-specific lives here. The framework *reads* it; it never
*contains* it. This is what lets the same binary serve a client running
`sit → staging → sanity` and another running `sit → uat → prod`.

```yaml
# gokata.yml — illustrative client config
suite: checkout-suite
base_url: https://api.example.com        # optional fallback for relative URLs
service_base_urls:                        # optional per-service origins
  auth: https://auth.example.com
timeout: 30s
retry: 3
retry_base: 250ms
retry_max_delay: 5s
retry_jitter: 0.2
http_log: true                            # default true
max_body_bytes: 10485760                  # default 10 MiB
cookies: false                            # opt-in in-memory cookie jar
proxy: http://proxy.example:8080          # unset keeps environment proxy
tls:                                      # file paths resolve from config dir
  ca_file: ./certs/ca.pem
  cert_file: ./certs/client.pem
  key_file: ./certs/client.key
  insecure_skip_verify: false

# Database configuration (v1.4.1)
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
    max_open_conns: 20
    max_idle_conns: 10

# HTTP transport configuration (v1.4.1)
http_transport:
  max_idle_conns: 100
  idle_conn_timeout: 90s
  tls_handshake_timeout: 10s
  expect_continue_timeout: 1s
  max_idle_conns_per_host: 10

# Service hosts configuration (v1.4.1)
service_hosts:
  - name: billing-api
    base_url: https://billing-primary.example.com
    timeout: 30s
    priority: 1
  - name: billing-api
    base_url: https://billing-backup.example.com
    timeout: 30s
    priority: 2

# Label namespaces — the framework ships NONE of these.
labels:
  stage:  {enum: [sit, staging, sanity]}             # client A's stages
  # stage: {enum: [sit, uat, prod]}                  # client B's stages — no code change
  ticket: {pattern: "^[A-Z][A-Z0-9]+-\\d+$"}         # open set → format-checked, not enumerated
  tier:   {enum: [smoke, regression, sanity]}        # purpose axis (industry standard)
  team:   {enum: [checkout, auth-team]}              # ownership axis

# Authoring source (0.6.19): yaml (with gokata gen) or go (no scenarios/*.yml)
authoring:
  source: go

# Ownership switches (0.6.15): framework defaults, older suites opt back in
events:
  owner: runner        # runner | hooks (hooks = client owns suite boundaries)
data:
  source: auto         # auto | hooks (legacy client-loaded fixtures)
```

| Concept | Owner | Notes |
|---|---|---|
| `service` | **framework reserved** | structural: owns keywords, drives journeys & mind map |
| `condition` | **framework reserved** | branch selector of a keyword |
| `fixture`, `data` | **framework-reserved label namespaces** | default provider's fixture selectors (0.6.21) |
| `stage`, `ticket`, `tier`, `team`, … | **client config** | arbitrary namespaces, each with `enum` or `pattern` |

Rules:

1. **Adding a namespace is a one-line config change, never a framework change.**
   Same for adding a stage, renaming a team, or dropping `project` entirely.
2. **Unknown namespace or value → `E006`** at lint time, with the valid set in
   the message. Typos die in the editor, not in a 3am CI run.
3. **One namespace is the *run context*** (today's `DATA_ENV`): clients name it
   in the top-level `run_context:` key (`stage`, `env`, `profile`) — there is no
   `runContext: true` marker on a label rule. The runner injects `DATA_ENV`
   from `--data-env` or the first value of that namespace in `POST /runs`
   labels; fixtures then resolve against `tests/data/<env>.yaml` or
   `tests/data/service/*/<env>.yaml`. `--filter` selects on labels.
4. **`labels.go` should die** (still pending): `Auth`/`Products`/`SIT`/`Staging`/
   `Sanity` constants remain in `suite/labels.go` and dogfood scenarios. Services
   are derived from the keyword registry; stages/tiers/tickets are declared in
   `gokata.yml`. Removing the constants is follow-up work, not shipped in v0.6.0.

> **Note on vocabulary in this document:** the examples use `stage` as the
> run-context namespace because that is this team's word. `env` is an accepted
> alias during migration; the framework itself never assumes either.

**Implemented in unit 0.1.4:** `config.Load` (searches upward for `gokata.yml`,
then `config.yaml`), `LabelRule` with `enum`/`pattern`, `run_context`, and
`E006` enforcement in `gokata lint`. `httpx` now reads the same file for
`base_url`/`timeout`/`retry`; `config.yaml` is deleted (still accepted as a
fallback filename).

**Client policy (0.8.3):** `httpx.Client` maps `base_url`, `timeout`, `retry`
onto one client. `timeout` is the default per-request deadline, applied only
when the request context has no deadline. `retry` is the number of extra
attempts for idempotent methods (`GET`, `HEAD`, `PUT`, `DELETE`, `OPTIONS`,
`TRACE`) on `429`/`5xx` responses or transport errors; `Retry-After` wins over
exponential backoff with jitter and is capped at 24h, so a broken header cannot
overflow the duration or park a run for days. A base URL and a relative target
are joined with exactly one slash, so a missing `/` cannot turn the host into a
longer name. TLS and proxy come from the client transport
(environment proxy by default), cookies from its jar, and a signing hook can
set headers before the first attempt. Request bodies are buffered once for
retries/logging; a body read failure returns an error response instead of
sending an empty body. A customized `http.DefaultTransport` does not break
transport construction: non-`*http.Transport` defaults fall back to standard
transport settings.

**Client config (0.8.9):** every `httpx` client policy above is configurable
from `gokata.yml`. `base_url` is optional; a relative request resolves its base
URL in this order: the request's service override (`httpx.WithService`) or the
current step service, then `Client.BaseURLResolver`, then
`httpx.SetBaseURLResolver` (each receiving that service and the request
context), then `service_base_urls[service]`, then `base_url`. An empty resolver
result falls through to the next source; an error or invalid URL stops the
request before sending. Absolute URLs and dry/scan stubs skip base URL
resolution. A missing mapping
returns an error naming the service. `base_url` and service entries must be
absolute `http(s)` URLs without credentials, query or fragment; `BASE_URL`
still overrides the file's global `base_url`.

`retry_base`, `retry_max_delay` and `retry_jitter` map the retry backoff
(defaults `250ms`, `5s`, `0.2`; jitter `0..1`). `http_log` defaults true and
uses a pointer so explicit `false` wins; `max_body_bytes` defaults to 10 MiB;
`cookies: true` creates an in-memory jar. `proxy` accepts `http`, `https`,
`socks5` or `socks5h`; omitted keeps environment proxy and `NO_PROXY` behavior.
`tls` reads CA/client cert/key files relative to the config file's directory,
validates them at config load, and clones the compiled TLS config per client.
Validation rejects bad durations, negative retry/body limits, out-of-range
jitter, invalid base/service URLs and bad proxy/TLS material. Precedence stays
defaults < `gokata.yml` < `BASE_URL` < explicit Go fields. `Client.Sign`
remains a Go extension point because signing cannot be expressed without a
provider-specific DSL.

**Config extensibility (decided):** parsing is **strict** — an unknown
top-level key is an error, so a typo fails at load instead of being ignored.
Clients extend the file through two sanctioned doors:
`extra:` (free-form data, passed through) and `plugins.<port>:` (config for a
port implementation, §2.5). Label namespace names remain fully open.

### 2.5 Pillars & plugin ports (the scalable shape)

Four pillars, one dependency direction — **adapters → runner/store → core**.
Core is pure (no I/O, no network, no Ginkgo, no package globals), which is
what makes it reusable by the CLI, the REST server, the LSP, and MCP tools
alike, and testable without a single socket.

```
 cmd/gokata   serve (REST/SSE)   gokata-ls   MCP tools      ← adapters (in)
 ────────────────────────────────────────────────────────
        runner/ (execute)     store/ (persist)              ← ports: Executor, Store,
 ────────────────────────────────────────────────────────      Queue, Secrets, Notifier
        CORE: suite · astx · registry · dsl · state · checks · graph
 ────────────────────────────────────────────────────────
        out:  render (formats) · EventSink · Tracker · Auth
```

| Port | Default impl | Plugin implementations | Phase |
|---|---|---|---|
| **Store** (runs, reports, events) | filesystem (`reports/`) | SQLite (0.5.1), Postgres, S3/object store | 3 / 5 (D4) |
| **Executor** (how a run happens) | spawn compiled suite binary | in-process, Docker/K8s job, remote agent | 3 |
| **Queue** (run dispatch) | in-process semaphore (`serve.Queue`, idempotent) | Redis / SQS / DB-backed — needed when `serve` runs multi-replica | 3 (scale deferred beyond v0.5.x) |
| **Secrets** | `secrets.Env` + `${VAR}` interpolation | `secrets.Files` (mounted files), Vault, AWS SM, K8s secrets | 3 |
| **EventSink** (live output) | `events.jsonl` | SSE, WebSocket, message queue | 3 |
| **Renderer** (suite model → view) | JSON + mermaid | mindmap, markmap, dataflow, coverage, HTML; OPML/dot are roadmap | 2 |
| **Report** (run result → document) | Ginkgo JSON *(raw, already produced)* | built-in HTML (0.5.3), Markdown, **JUnit XML** (CI ingest); client formats via `report.Register`, layouts via `plugins.report.templates`; PDF deferred, Slack/email body later | 3 (data) / 5 (formats) |
| **Notifier** (run finished) | log line | webhook, Slack, email | deferred beyond v0.5.x |
| **Tracker** (traceability) | none | Jira/other (activates B4) — deferred beyond v0.4.0 | deferred |
| **Auth** (REST) | none *(default — D5)* | basic (0.3.6, audited 0.5.4); token, mTLS deferred — adapter-level plugin middleware | 3+ |
| **KeywordKind** | `http` | database, web, grpc — *client-registered* (B1) | client-side |

**Plugin mechanism (deliberately boring):** in-process registry + config
selection — `plugins.store: {type: sqlite, dsn: …}` in `gokata.yml` resolves
through `RegisterStore("sqlite", factory)`, the *same pattern* as label
namespaces (§2.4),
keyword kinds (B1), and the existing `Checker` strategy in `checks/`. Go's
`plugin` package is ABI-fragile and cross-compile-hostile; heavy external
integrations should be **subprocess/HTTP adapters**, not `.so` files. Switching
`plugins.store.type` starts with an empty store: filesystem→SQLite migration
is not part of 0.5.1 (D4).

**Scalability rules this shape buys:**

1. **`serve` is stateless** — every run's state lives in `Store`, so N server
   replicas work immediately; the `Queue` port is the only thing that grows
   from single-node semaphore → Redis/SQS (deferred beyond v0.5.x).
2. **Events are persisted, not just streamed** → SSE clients can reconnect and
   replay from `Store` (and history/trend phase 5 reads the same data).
3. **Core purity** = `gokata lint` runs in CI with zero config, zero DB, zero
   network — the linter never needs infrastructure.
4. **Retention is a Store policy** (keep N days / N runs), not scattered
   `os.Remove` calls — otherwise artifact GC becomes the thing that breaks
   prod first.
5. **Idempotent run submission** (`idempotencyKey` on `POST /runs`) — CI
   retries must not double-execute; belongs to the Queue port.
6. **History/trend stays a derived per-request view** — bounded artifact reads
   and no cross-request cache or stored aggregates; redaction snapshots the
   process environment once per request, stream or report (0.5.5).

### 2.6 Versioning model — three axes, only one of which is code

"runner v1.1 requires core v2.4" is a real requirement, and Go modules express
it natively — but the split is *earned*, not assumed.

**Landing order:** Axis 2 (`suiteVersion`) ships in **phase 1** — a version
field must exist *before the first byte is persisted*, because retrofitting
versions into stored data is the classic impossible task. Axis 1's discipline
= milestone tags from day 1 (§2.3 rule 3). Axis 3 (`/v1`) arrives with
`serve` in phase 3. Layering them this way is cheap precisely because it's
decided now rather than discovered later.

**Release train — phase number = minor version:**

| Phase | Tag | Ships |
|---|---|---|
| plumbing | `v0.0.x` ✅ | package skeleton (§2.1 split, module at repo root), renames (`S`→`Scenario`, `ctx`→`state`), `suiteVersion` + `gokata --version`, **redaction (§5.3)**, CI |
| 1 | **`v0.1.0`** ✅ | suite model + `astx` + `gokata lint` + `gokata.yml` |
| 2 | **`v0.2.0`** ✅ | `mode=scan`, graph/mindmap emits |
| 3 | **`v0.3.0`** ✅ | `serve`, runner, store-fs, reports |
| 4 | **`v0.4.0`** ✅ | scenario editing, LSP, MCP tools |
| 5 | **`v0.5.0`** ✅ | history/trend, reports, security & performance audits |
| 6 | **`v0.6.0`** ✅ | real-Ginkgo compatibility, client scaffold, run/report CLI, workspace runs, web console, container deploy, runner-owned events, client-owned fixtures |
| 7 | **`v0.7.0`** ✅ | version stamp fix, `store/sqlite` split, workspace report templates, runner lifecycle states, W103/W104, live SSE, coverage-gap journey console |
| 8 | **`v0.8.0`** ✅ | client layer (`httpx/request`, `httpx/response`, configured `httpx`), strict `validate`, Ginkgo parity, security/performance hardening, config completeness |
| 9 | **`v0.9.0`** ✅ | shadcn-style templ console pass and small deployment tweaks |
| 10 (schema freeze) | **`v1.0.0`** | suite schema + REST `/v1` frozen; shadcn-templ console; deprecated aliases removed - *from here, breaking = major* |

Rules: **tags are hand-made.** Unit tags are small pre-releases
(`v0.2.0-rc.1`, `-rc.2`, …); the phase closer is a plain tag (`v0.2.0`) whose
notes carry the detail. Merges stay untagged. On `0.x`, breaking changes were
allowed in a minor (standard SemVer pre-1.0 contract), which is why `v1.0.0` is
tied to the *schema freeze*, not to a calendar. From `v1.0.0`, strict SemVer
applies: additive fields are minors, breaking Go API / suite schema / REST
changes require a major (`v2.0.0` or `/v2`). A tag with a suffix publishes as a
pre-release; plain tags publish as Latest. PRs are optional while the core
moves fast; the maintainer may adopt a PR flow for later phases.

**Axis 1 — module semver (Go API).** Deferred ladder:

| Stage | Trigger | Shape |
|---|---|---|
| **A (now → v1)** | default | **one `go.mod`, one tag** — all pillars move together. *Precedent verified: Ginkgo itself ships a single `go.mod`, DSL + CLI on one version* |
| **B** | divergent release cadence, **or** a consumer wants core-only (lint in CI without runner/serve deps) | **multi-module monorepo**: `runner/go.mod`, `store/go.mod`, `serve/go.mod`; tags become `runner/v1.1.0`, `store/v0.3.0`, root stays `v2.4.0`. *Precedent: `golang.org/x/*`, `cloud.google.com/go/*`* |
| **C** | org/team boundary forces it | separate repos (§2.3 already anticipates this) |

At Stage B the compatibility requirement is a literal line of code:

```go
// runner/go.mod
module github.com/<org>/gokata/runner
require github.com/<org>/gokata v2.4.0   // ← "runner v1.1 needs core v2.4"
```

Go's MVS resolves it, the compiler enforces it — **no compatibility matrix
spreadsheet, no docs to keep in sync.**

**Phase 7 decision (2026-12-16): stay single-module.** Stage B is deferred until
a real trigger appears (an external adapter author or a core-only consumer).
Dependency hygiene is solved at package level: `store/sqlite` is a subpackage
so `store` stays stdlib-only. The dashboard stays `web/` + `cmd/gokata-web` in
the same module and is deployed as a separate image target.

**Phase 8 decision (2026-12-17): prebuilt client + validation packages.**
`httpx` splits by responsibility into pure `httpx/request` and `httpx/response`
plus the transport/config client; assertions live in top-level `validate`
through `checks`. `gokata.yml` (plus `BASE_URL` and hooks) drives client policy,
service base URLs and resolver lookup so suites do not copy client code.
Validation Phase A is strict JSON Schema plus direct Gomega assertions; Phase B
(OpenAPI adapters, schema registries, JSON Pointer extraction, typed decode
ergonomics, GJSON) is deferred until suite demand. Phase 9 delivered the
shadcn-style templ console pass and small deployment tweaks (`v0.9.0`).

**Stage B mechanics - one branch, tag-per-module (there is no "multiple main"):**

`main` stays singular forever. Version lines are *tags*, and Go interprets a
tag's prefix as the module's directory path — so per-component versioning
needs zero branching:

```
main ──●──●──●──●──●──●──► (single branch, always)
  tag:  v1.0.0    runner/v1.1.0    v1.1.0    store/v0.3.0
        ▲root module              ▲root      ▲subdir modules
```

| Module lives at | `go.mod` declares | Release tag |
|---|---|---|
| `/` (core) | `module github.com/<org>/gokata` | `v2.4.0` |
| `/runner` | `module github.com/<org>/gokata/runner` | `runner/v1.1.0` |
| `/store` | `module github.com/<org>/gokata/store` | `store/v0.3.0` |

`go get github.com/<org>/gokata/runner@v1.1.0` resolves tag `runner/v1.1.0`
through the Go module proxy automatically — consumers never see the repo
layout. GitHub CI handles releases with a tag-pattern trigger:

```yaml
on:
  push:
    tags: ['v*', '*/v*']        # root tags AND subdir tags
jobs:
  release:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - id: mod
        run: |
          TAG="${GITHUB_REF_NAME}"
          MODULE="${TAG%/*}"; [ "$MODULE" = "$TAG" ] && MODULE="."
          echo "dir=$MODULE" >> "$GITHUB_OUTPUT"
      - run: go test ./...       # changed module + everything depending on it
        working-directory: ${{ steps.mod.outputs.dir }}
      - run: gh release create "$GITHUB_REF_NAME" --generate-notes
```

Rules:
1. **Tag only from `main`, after merge** — a tag names a commit on the branch.
   No release branches until a major version must be maintained in parallel.
2. **Tag prefix must equal the module directory** — Go rejects mismatches, so
   the layout itself enforces correctness.
3. Push-to-main CI runs tests for *changed modules + reverse deps* (path
   filters); the tag job does the release.
4. A module crossing **v2+** renames its path (`/runner/v2`) — that's the only
   point where a `release/2.x` branch earns its keep.

**Axis 2 — `suiteVersion` (wire format).** Suite-model JSON, event envelopes, mindmap
exports. *This is the version that matters most*, because the Store persists
events and the suite model, and the dashboard consumes them: readers must accept `≤ current`
versions and **never rewrite stored history** (a run written under `suiteVersion:
3` stays readable forever). Independent of module semver.

**Axis 3 — REST API version.** Path prefix `/v1` on `serve`; additive fields
don't bump it, breaking changes do. Independent of both axes above.

**Rules:**
1. Don't split modules before a real reason (Stage A covers phases 0–5 as
   planned).
2. Frozen import paths (§2.3 rule 1) make Stage B a *go.mod-addition* — zero
   code moves, ever.
3. Core stays dependency-light so any pillar can require it without cycles.
4. **In-process plugins** (store-s3, notifier-slack, …) compile against core →
   they share its version. **External adapters** (HTTP/subprocess) can't — they
   handshake `suiteVersion` instead.

---

## 3. Modes and emits

### 3.1 Modes (mutually exclusive, one enum)

| Mode | Executes step code | Network | Assertions | Use |
|---|---|---|---|---|
| `validate` | ❌ | ❌ | ❌ | parse + lint the suite model — the linter |
| `scan` | ✅ stubbed | ❌ | **recorded** | enrich the model: asserts, requires/produces, graph |
| `dry` | ✅ stubbed | ❌ | recorded | rehearsal of a real run |
| `real` | ✅ | ✅ | **enforced** | actual execution |

Mapping from today's flags:

```
DRY_RUN=true                      → mode=scan  (or dry)
LIST_MODE=true                    → mode=validate --print
GRAPH_MODE=true + DRY_RUN=true    → mode=scan --emit graph,mindmap,events
DATA_ENV                          → fixture environment (single path segment)
```

Wire names: `GOKATA_MODE` selects the enum, `GOKATA_EMIT` takes the comma
list of emits, `GOKATA_EVENTS_FILE` the NDJSON path. The historical flags
(`LIST_MODE`, `DRY_RUN`, `GRAPH_MODE`, `EVENTS_FILE`) were removed at
`v1.0.0` and are ignored. Today the test process reads the env vars
(`GOKATA_EMIT`); the `--emit` flag in older unit notes was never shipped.

`scan` and `dry` differ only in *intent and default emits*; they may share an
implementation. If we collapse them, keep both names as aliases — agents and
humans search for "dry run".

### 3.2 Emits (orthogonal flags)

Historical emit names below are now `GOKATA_EMIT` values: `graph` (`.mmd`), `mindmap` (mermaid `mindmap` + markmap),
`dataflow` (`.mmd` of context keys), `coverage` (markdown
K002/K008/K003 matrix) and `dashboard` (`web/journey.json` for the bundled
dashboard) join `events` (NDJSON), `suite` (JSON) and
`report[:format]` — default `report` = Ginkgo's own JSON (the "basic"
one), with `report:html`, `report:junit`, … as renderers come online (§9);
`report:pdf` is deferred. The emit suffix is parsed but not consumed by a CLI
verb today — rendering is on demand in `serve`/`mcp`.

`suite` is the enriched model: `keywords[]` carries captured asserts and
dataflow, scenario steps carry the keys they read/write, and `scenarios[].deps`
records the dataflow edges. It is produced by `mode=scan` and redacted (§5.3)
before it leaves the process.

**Mode decides behavior; emit decides artifacts.** Never add a new mode just
to get a new file. (Naming note: `scan` is a *mode* — execution behavior; the
projections it feeds live in the `graph/` package. Mode ≠ package.)

---

## 4. Suite model — the single source of truth

### 4.1 Authoring format (YAML, committed, diffable)

**File granularity (decided D2): one file per feature/service.**
`scenarios/products.yml` holds every products scenario; `scenarios/auth.yml`
every auth scenario. Feature-level review, few files, and a natural future
home for shared `Background:` step sequences.

```yaml
# scenarios/products.yml — one file per feature/service (D2), a list of scenarios
# $schema: https://raw.githubusercontent.com/<org>/gokata/main/scenario.schema.json
scenarios:
  - scenario: E2E: Login then get product
    service: products            # owner / regression grouping (structural, framework-reserved)
    labels:                      # client-declared namespaces (§2.4) — shape: decided D10
      fixture: [e2e-login]       # primary fixture selector (0.6.21); data: is the explicit fallback
      stage: [sit, staging]      # ← example client values
      ticket: [PROJ-123]         # ← example client values
    serial: false                # D6: PARALLEL is the default; serial: true opts this
                                 # scenario out of parallel scheduling (costly shared
                                 # resources, order-dependent side effects)
    steps:
      - {endpoint: login,       service: auth,     condition: success}
      - {endpoint: get-product, service: products, condition: success}
  # …further scenarios of this feature follow in the same file
```

> **Format note (shipped in v0.1.1):** the file is a `scenarios:` **list** —
> D2 puts a whole feature's scenarios in one file, so a bare top-level
> mapping can't hold them. The parser (`gokata suite`) and the generated
> `scenario.schema.json` both enforce exactly this shape.

**Hooks and ordered containers (0.8.5):** a scenario may declare optional
`before:`, `after:` and `defer:` step lists (same step shape as `steps:`).
`before` runs before `steps`, `after` runs after `steps`/`StepsFunc`, and
`defer` runs last in reverse order; `after` and `defer` run on failure too.
Top-level `ordered: true` on a scenario file puts the generated service
`Describe` under Ginkgo's `Ordered` decorator, so its specs keep declaration
order; per-scenario `serial: true` is hoisted to that container (Ginkgo rejects
a `Serial` spec inside an ordered container that is not itself serial). Go-mode
suites call `suite.RunOrderedScenarios`, which emits that container and hoists
`Serial`; setting `Scenario.Ordered` alone orders nothing, it only suppresses
the per-spec `Serial` decorator. Ordered containers and label filters do not
compose: `--label-filter` that selects part of an ordered chain skips the
producers earlier specs rely on, and lint cannot see the filter. Journeys should
use labels and per-spec `requires`/`produces`, not ordering; treat `ordered:` as
a last resort for suites that are never filtered.

**Fixture lookup (D8, revised 0.6.21):** `state.DataProvider` resolves blocks.
The default YAML provider selects in order: `fixture` label, `data` label,
explicit `data:` key (explicit fallback), scenario name. A client hook can
register a provider backed by a database or API. Names and labels are inputs,
not fixtures themselves; omitting `data:` no longer means "no fixtures".

Reserved for later (do not implement yet, but do not paint us into a corner):
`steps[].with:` (per-step parameters), `steps[].retry:`, `when:`/`meta:`.

### 4.2 Suite model (JSON, generated — never hand-edited)

```jsonc
{
  "suiteVersion": 1,
  "suite": { "name": "my-suite", "ref": "abc1234", "generatedAt": "..." },
  "keywords": [                       // ← DETAIL LEVEL: the reusable truth, captured ONCE
    { "service": "auth", "endpoint": "login",
      "conditions": ["success", "invalid-credentials"],   // declared (RegisterConditions)
      "asserts":   [ {"kind":"status","expected":200},
                     {"kind":"not-empty","path":"accessToken"} ],  // union across branches
      "branches": [                                   // per-condition detail (astx, D11)
        { "condition": "success",             "produces": ["token"],
          "fixtures": ["username","password"],
          "asserts": [ {"kind":"status","expected":200},
                       {"kind":"not-empty","path":"accessToken"} ] },
        { "condition": "invalid-credentials", "fixtures": ["username","password"],
          "asserts": [ {"kind":"status","expected":400} ] }
      ],
      "requires": [], "produces": ["token"],
      "source": "tests/steps/service/auth/login.go:18" }
  ],
  "scenarios": [
    { "name": "E2E: Login then get product",
      "service": "products",
      "services": ["auth", "products"],       // derived
      "journey": true,                         // derived: >1 service
      "labels": { "stage": ["sit","staging"],   // client namespaces (§2.4)
                  "ticket": ["PROJ-123"] },     // example client values
      "steps": [
        // asserts are NOT duplicated here — they live on keywords[] (reusable,
        // captured once). A step merely REFERS to its keyword by
        // (service, endpoint, condition). Scenario keeps only what is
        // scenario-specific: the dataflow keys read/written at this position.
        { "endpoint": "login", "service": "auth", "condition": "success",
          "requires": [], "produces": ["token"] },
        { "endpoint": "get-product", "service": "products", "condition": "success",
          "requires": ["token"], "produces": ["product_title"] }
      ],
      "deps": [ {"from":"login","to":"get-product","key":"token",
               "fromService":"auth","toService":"products"} ]   // dataflow edges
    }
  ],
  "nodes": [ {"id":"n_auth_login_success","label":"login/success","service":"auth"} ],
  "edges": [ {"from":"start_...","to":"n_auth_login_success","scenario":"...","crossService":false} ],
  "labelIndex": {                          // namespace → distinct values (filter chips, lint)
    "service": ["auth","products"],        // derived from the keyword registry
    "stage":   ["sit","staging","sanity"], // example client namespace
    "ticket":  ["PROJ-123"]                // example client namespace
  }
}
```

**Granularity contract (why Ginkgo never sees details):** Ginkgo's unit is the
spec = the *scenario*. It owns selection (`Label`), scheduling (parallelism),
`Serial`, retries and reporting — "the main thing". Everything finer than a
scenario (keyword registry, asserts, dataflow) and everything coarser (Run
lifecycle, runner, REST) is gokata's own. Detail information reaches a run only
as *data inside the spec* (`AddReportEntry`, `step`/`assertion`/`http` events);
detail-level *checking* never runs inside Ginkgo's lifecycle — it is static
(`gokata lint`) or scan-time.

Capture sources: `asserts` + `requires`/`produces` on **keywords[]** and
`requires`/`produces` on **scenario steps** are **produced by `mode=scan`**
(they require executing step code against a stubbed HTTP layer); everything
else comes from `mode=validate` alone. This is the contract between the cheap
linter and the expensive scanner.

Two ways to obtain the enriched model, same merge:
`GOKATA_MODE=scan GOKATA_EMIT=suite` writes it during the run (`SUITE_OUT`
picks the path), or `gokata suite --events <ndjson> --steps <dir>` merges a
finished stream with astx detail offline. Events carry the step identity
(`service`/`endpoint`/`condition`), so neither path parses display names.

### 4.3 Validation rules — two passes, two granularities

**Pass 1 — detail/keyword level (`K`-series).** Runs against the registry with
*zero scenarios* — this is the "check each reusable detail" pass:

| Code | Severity | Rule |
|---|---|---|
| `K001` | error | keyword declares a condition with no implemented branch *(needs declared conditions — see D11)* |
| `K002` | warning | keyword registered but referenced by no scenario (dead detail) |
| `K003` | warning | keyword produces a context key no scenario consumes |
| `K004` | error | keyword requires a fixture key no scenario's `data:` provides *(only when at least one scenario selects a fixture block; a hook-based suite gets `W104`)* |
| `K005` | error | service directory contains Go source but no `Execute*` method |
| `K006` | error | raw Gomega (`Expect`/`gomega.`) inside keyword code - must use `validate.*` or `checks.Assert(check, fn)` *(custom validators belong in top-level `validate`; no escape hatch is implemented)* |
| `K007` | warning | not statically analyzable: non-literal `case`, unnamed condition parameter, or nested `switch` on the condition — declare conditions with `RegisterConditions` |
| `K008` | warning | branch condition is not referenced by any scenario (dead condition) |

**Pass 2 — scenario reference level (`E`/`W`-series):**

| Code | Severity | Rule |
|---|---|---|
| `E001` | error | unknown `service` (not in registry) |
| `E002` | error | unknown `endpoint` for that service |
| `E003` | error | unknown `condition` — *message lists the declared conditions* |
| `E004` | error | step requires a context key that **no keyword anywhere produces** (a typo or missing implementation) |
| `W105` | warning | step reads a context key before any step *in this scenario* produces it (ordering smell, not a typo) |
| `E005` | error | duplicate scenario name (fixture lookup is name-keyed) |
| `E006` | error | label namespace undeclared in `gokata.yml`, or value violates its `enum`/`pattern` *(message lists valid values)* |
| `E007` | error *(validate-time)* | data file references `${VAR}` not present in the run environment — reported by `validate`/`secrets`, not by `gokata lint` |
| `W101` | warning | scenario declares no labels → never matches any run filter |
| `W103` | warning | explicit `data:` key declared but no matching block exists in any `tests/data/**/*.yaml` (0.7.5; skipped when `data.source: hooks`) |
| `W104` | warning | scenario reads test data (`TestContext.TD*`, static via AST) but selects no fixture: no `data:` key, no `fixture`/`data` label, and no block named after the scenario (0.7.5; skipped when `data.source: hooks`) |
| `W106` | warning | a `fixture`/`data` label value is absent from every `tests/data/**/*.yaml` (0.6.15; label checks in 0.6.21; skipped when `data.source: hooks`) |
| `W107` | warning | `tests/scenarios/generated_test.go` differs from the output of `gokata gen` (full parity); suites without a generated file fall back to comparing scenario names; skipped when `authoring.source: go` (0.6.17–0.6.19) |
| `W110` | warning | label value used in more than one namespace: Ginkgo labels are flat, so `--label-filter=<value>` selects both (1.4.5) |

`gokata lint` = `mode=validate` running **both passes**. Exit code 1 on any
`E` or `K0xx error`. ms-level, no execution, no network. **The REST runner
calls it before spawning anything.**

**Implemented in unit 0.1.3:** `K002`, `K003`, `K006`, `K007`, `K008`,
`E001`–`E005`, `W101`, `W105`. **Unit 0.1.4 added:** `K001` (declared vs
implemented conditions, read statically from `RegisterConditions` calls) and
`E006` (label namespaces and values). **Unit 0.6.15 added:** `W106`.
**Unit 0.7.5 added:** `W103` (explicit `data:` key) and `W104` (TD* read with
no fixture selector/fallback block). Deferred: `K004`/`K005` (need the runtime
registry). `E007` is enforced by `secrets/` at runtime.

> **How details are extracted (D11) — basic AST, same trick as Ginkgo:**
> Ginkgo itself ships `ginkgo/outline` — a pure `go/ast` walker over
> `*ast.CallExpr` that reads suite structure without executing anything. gokata
> does the same over `steps/**/*.go`: method names (`Execute<Endpoint>` →
> endpoint + `file:line` for the model's `source:`), string-literal `case` clauses →
> conditions, `Set`/`Get` literals → produces/requires, `TD*` literals →
> fixture keys, `validate.StatusCode(…, 200)` literal args → asserts. All static,
> ms-level, no process spawned.
>
> **Escape hatch:** what AST can't see (non-literal `case` values) must be
> declared explicitly — `registry.RegisterConditions("login", "success",
> "invalid-credentials")` — and `K007` flags undeclared dynamic cases.
> `mode=scan` remains the third source: it cross-checks declared vs.
> implemented branches and captures *computed* expected values.
>
> **Convention (enforced by `K006`):** keyword code must emit structured
> checks — `validate.*` or `checks.Assert(check, fn)` for custom
> validations — never raw `Expect`, which bypasses the `Checker` seam and would
> be invisible to scan.
>
> **Response assertions (0.8.4, package split in 0.8.7):** top-level
> `validate` holds `StatusCode`, `Header`, `Contains`, `Regex`, `HasField`,
> `BodyField`, `ErrorMessage`, `JMESPathValue`/`Exists`/`NotEmpty`/`GreaterThan`,
> `Length`, `Latency`, `Schema` (JSON Schema) and `Eventually` (polls a fetch
> func until a check returns nil; a scan/dry run fetches once and records
> without waiting). `Schema` validates `RawBody` as strict JSON when
> `Content-Type` is JSON (`application/json`, `text/json` or `*/*+json`),
> rejects truncated bodies, preserves number precision via `json.Number`,
> asserts schema `format` keywords, and caches compiled schemas by canonical
> content hash. Response-based assertions reject nil responses and transport
> errors before inspecting status, headers or body.
> `checks.RealChecker` emits each structured `Check` as an `assertion` event
> (pass or fail; a failed check re-raises the panic so the spec still fails),
> and `DryChecker` records it with `Actual` dropped. Direct assertions keep
> running Gomega `Expect` inside the check closure; JMESPath validators run the
> query once per assertion.

---

## 5. Run lifecycle

### 5.1 States

```
queued → validating → provisioning → building → running → collecting → PASSED
             │             │            │           │                    FAILED
             │             │            │           │                    TIMED_OUT
             └─────────────┴────────────┴───────────┴──▶ ERROR           CANCELLED
```

`serve.LocalRunner` drives `runner/state.go` and persists each intermediate
status through REST/CLI/MCP: `queued` (written by the caller), `validating`,
`provisioning`, `building`, `running`, `collecting`, then the terminal outcome.
A pre-built binary passes through `provisioning` and `building` without work.
Cancellation marks the run terminal and later transitions are ignored.

| State | Meaning | Failure here is… |
|---|---|---|
| `queued` | accepted, waiting for a slot | — |
| `validating` | `mode=validate` on the suite model (ms, no process) | **test** failure (bad spec) |
| `provisioning` | git fetch + worktree @ SHA | infra `ERROR` |
| `building` | `go test -c` if `bin/<repo>/<sha>/<pkg>` absent | infra `ERROR` |
| `running` | subprocess alive, events streaming | see outcome |
| `collecting` | parse exit code + report + events → artifacts | infra `ERROR` |
| `passed` / `failed` | **test** outcome (from Ginkgo summary) | terminal |
| `error` / `timed_out` / `cancelled` | **infra** outcome | terminal |

**Deadlines (1.2.1).** `timed_out` is set by the run deadline, not by Ginkgo:
`serve --run-timeout` (30m default, 0 disables), a project's `timeout:`, or a
request's `timeout` (capped by `--max-run-timeout`). The clock starts after
`validating`, so queue wait and local validation are never charged. It covers
`provisioning`/`building`/`running`; a fired deadline is terminal immediately.
Stopping sends SIGTERM to the suite's process group, waits `--kill-grace`, then
SIGKILLs. On Windows the tree is ended with `taskkill /T /F`.

**Live deadline and timings (1.2.2).** `POST /v1/runs/{id}/deadline` with
`{"timeout":"45m"}` or `{"extend":"10m"}` changes a live run's limit, bounded by
`--max-run-timeout`; the response carries the limit and what remains. Every run
writes `timings.json` and `GET /v1/runs/{id}/timings` returns it:

- `validating` — suite-model checks;
- `provisioning` — total, plus `fetch_ms` and `worktree_ms`;
- `building` — total and `cache_hit`;
- `running` — total, split into `setup_ms`, `execute_wall_ms`,
  `execute_busy_ms`, `teardown_ms` from the report's spec start times;
- `collecting` — total, split into `events_ms`, `report_ms`, `artifacts_ms`;
- `slowest_specs` — the five longest specs.

Execution stages are derived from Ginkgo's own report, never from client
instrumentation; suite setup and teardown are the gaps around the spec span.

**Test outcome ≠ infra outcome** — CI and the dashboard must treat them
differently (a red build is not the same as a broken runner).

**Parallelism (D6):** Ginkgo owns scheduling. `--procs` is a CLI-only flag,
not a flag on the suite binary: REST and MCP reject `procs > 1`, `LocalRunner`
ignores the field, and parallel runs must be driven by the Ginkgo CLI
(`ginkgo --procs=N`) outside the REST runner (a real parallel Executor is
deferred). A scenario that
cannot share a run concurrently — costly shared resources, stateful sandboxes,
order-dependent side effects — declares `serial: true`, and Ginkgo's `Serial`
decorator holds it out of the pool. Authoring rule: if two scenarios genuinely
depend on each other's *output*, they aren't two scenarios — they're one
scenario with two steps (the dataflow in §4.2 already models exactly that), so
lint pushes toward merging rather than growing cross-scenario ordering. Where
Ginkgo's `Ordered` container is still wanted, `ordered: true` at the top of a
scenario file is the YAML opt-in (§4.1).

**Ginkgo parity (0.8.5):** real runs annotate every step with Ginkgo's `By`;
framework diagnostics (`dsl`, `httpx` request/response/retry lines, validate
names) go through `state.Console`, which `suite` points at `GinkgoWriter`, so
Ginkgo captures them in `CapturedGinkgoWriterOutput`. `POST /runs` and
`gokata run` accept `seed` / `flakeAttempts` and pass `--ginkgo.seed` /
`--ginkgo.flake-attempts`; the run record stores the requested seed and the
runner replaces it with Ginkgo's actual seed from the report. `report.Normalize`
exposes `Seed` on the result plus `Attempts`, `Flaky` and `Output` on each spec
and redacts that output like other free text.

### 5.2 Execution hierarchy (events already encode this)

```
Run
 └─ Suite            suite_start / suite_end
     └─ Spec         (ginkgo It — selected by label-filter)
         └─ Scenario   scenario_start / scenario_end
             └─ Step       step          "hit login from auth with condition success"
                 ├─ Request    http      ▶ POST … ◀ 200 (507ms)
                 └─ Assertion  assertion  {kind, path, expected, desc}
```

Plus dataflow events `produces` / `requires` (emitted only in scan modes).

### 5.3 Event envelope (NDJSON — already implemented, keep it)

```jsonc
{ "type": "scenario_start", "timestamp": "2026-12-13T10:00:00.123Z",
  "data": { "name": "...", "labels": [...] } }
```

A run is identified by the store record (`run-<hex>`) and the artifact path,
not by a field in each event. **Redaction is mandatory at every output boundary.**
Key-based masking (`password`, `passwd`, `pwd`, `token`, `authorization`,
`secret`, `cookie`, `api_key`, `api-key`, `apikey`, `credential`, `private_key`,
`private-key`, `privatekey`, `access-key`) covers `EmitEvent`, the `▶/◀` console log,
history and report JSON. Free text (`Spec.Message`, `Spec.Output`, `scenario_end.error`,
URLs) passes through `events.RedactText`/`RedactURL`: values of
credential-named environment variables (at least 8 characters), PEM private
keys, URL userinfo/query credentials, `Authorization:` values, bearer tokens
and JWTs. `report.Render` applies `report.RedactResult`, so every format —
including client renderers — sees masked messages. Not masked: generic base64
or hashes, URL path segments, `${VAR}` placeholders (they name variables, so
E007 must keep them), mounted-file values, and the raw `ginkgo.json` artifact
(D12). One-shot helpers capture a fresh environment per call; hot loops hold an
`events.Redactor` for the duration of a stream, request or report.

---

## 6. REST API surface (phase 3)

Frozen at `v1.0.0`; additive fields and routes may ship in `v1.x`, while
breaking changes move to `/v2` (D13). Pinned by `serve/contract_test.go`.

```
GET    /healthz                  unauthenticated liveness probe ("ok", outside /v1)
GET    /readyz                   readiness: 503 while the server drains (1.2.3)
GET    /metrics                  Prometheus text: up, runs by project/status, queue (1.2.4)
GET    /v1/suite                 suite model (validate-mode output); ?project= loads that project's model from its branch (1.3.3)
GET    /v1/suite/mindmap         mermaid mindmap / markmap (?project=)
GET    /v1/suite/journey         graph.Journey JSON for the web console (0.6.12, ?project=)
GET    /v1/suite/keywords        registry: services → endpoints → conditions (?project=)
GET    /v1/suite/coverage        suite-only coverage matrix (0.7.7, ?project=)
GET    /v1/source/status         dev checkout HEAD/key/dirty (0.6.17)
POST   /v1/source/rebuild        prebuild the dev binary; no tests run (0.6.17)
POST   /v1/lint                  {suite} → findings[]        (same engine as gokata lint)

POST   /v1/runs                  {project?, ref?, timeout?, mode, filter, labels?, emits, procs?, seed?, flakeAttempts?} → {runId}
GET    /v1/projects              configured project names, sorted (1.1.3)
GET    /v1/projects/{p}/refs     branches, tags and the project's default branch (1.1.4); ?refresh=1 refetches
GET    /v1/queue                 slots, running, waiting and live runs (1.2.3)
GET    /v1/runs?status=&label=&project=&ref=&limit=&offset=
                                 recent runs + states (filters/pagination; X-Total-Count)
GET    /v1/runs/trend?window=&buckets=&label=&project=&ref=
                                 pass-rate buckets over recent runs (0.5.2; project defaults to its branch, 1.1.5)
GET    /v1/runs/flakes?window=&minRuns=&label=&project=&ref=
                                 scenarios that both passed and failed (0.5.2; same scoping)
GET    /v1/runs/{id}             state, outcome, ginkgo summary
GET    /v1/runs/{id}/history     persisted, redacted event timeline (0.5.1)
GET    /v1/runs/{id}/timings     phase durations in milliseconds (1.2.2)
GET    /v1/runs/{id}/events      SSE live stream (NDJSON → text/event-stream)
GET    /v1/runs/{id}/report?format=…
                                 rendered report (default json; html/markdown/junit;
                                 pdf deferred). Raw artifacts are read from Store by
                                 the renderer, not downloaded.
POST   /v1/runs/{id}/cancel
POST   /v1/runs/{id}/deadline    {timeout}|{extend} → limit/remaining (1.2.2)
DELETE /v1/runs/{id}             purge artifacts

GET    /v1/scenarios             ← alias into the suite model for the editor
POST   /v1/scenarios             write YAML back to the suite repo (phase 4)
```

The router serves only `/v1` routes plus `/healthz` (legacy unversioned paths
return 404); the dashboard moved out of `serve` into `gokata-web` (0.6.12) and
reads only through these routes. Every route that serves suite-model data
applies §5.3 redaction (0.6.14).

Runner pipeline behind `POST /runs`:

```
validate(§4.3) → workspace(git fetch + worktree@full SHA, 0.6.11) → build(bin/<repo>/<sha>/<pkg>, cached)
  → spawn(subprocess in checkout: EVENTS_FILE + GOKATA_EVENTS_FILE, GOKATA_MODE,
           GOKATA_EVENTS_OWNER, GOKATA_DATA_SOURCE, optional DATA_ENV,
           GOKATA_DATA_FILE cleared, --ginkgo.json-report, --ginkgo.label-filter,
           optional --ginkgo.seed, --ginkgo.flake-attempts)
  → tail(events.jsonl → SSE) → collect(exit code + report → artifacts)
The runner writes suite_start/suite_end and merges per-process files (0.6.15).
`serve --binary PATH` keeps the pre-built path; `--repo` enables ref-based runs.
```

Run records carry `project`, `repo` (normalized, never credentials), `ref` (as
requested: branch, tag or commit) and `sha` (the resolved commit), so a queued
run names its branch before the fetch (1.1.1). `ref` and `sha` are separate
fields; nothing is overwritten on resolution. `--repo` runs report project
`default`; `--projects` runs name the configured project (1.1.3), and a request
may omit `project` only while exactly one is configured.

A named ref is always refetched and resolved to its commit, so a branch run is
never a stale tip; `ref` may be omitted only when the project sets `branch`.
A commit ref is fetched only when the mirror lacks it (1.1.4).

Concurrency = a supervisor around `spawn`: `--concurrency` slots globally and
`max_concurrency` per project. With `--projects`, `POST /v1/runs` returns once
the run is queued (1.2.3), so a trigger never holds a connection for the length
of a suite; poll `GET /v1/runs/{id}` or follow its SSE stream. `--repo` and
`--binary` stay synchronous. A restart marks runs left non-terminal as `error`
with `interrupted.txt`; SIGTERM drains: live runs are cancelled, then requests
are shut down. Isolation = separate OS process per run (package-level globals in
`state/` are process-wide, not cross-run persistent).

**Security surface (0.8.6).** `ref` on `POST /v1/runs` is validated as a commit,
branch or tag name (git ref rules, no option-like values) in the request
validator and again by the runner;
writes (`POST /v1/runs`, `POST /v1/source/rebuild`, and both console POST forms)
reject cross-origin browser requests. Console POST forms also carry a
per-process `csrf_token` hidden field checked in constant time. `POST /v1/runs`
and `POST /v1/source/rebuild` are rate-limited per server by token buckets
(run: burst 5 / 1 per second; rebuild: burst 3 / 1 per 10 seconds) and return
429 with `Retry-After` when exhausted. `GET /v1/runs/{id}/events` caps
concurrent streams at 16 per server and closes an idle stream after 5 minutes
without a new event; the web SSE proxy applies the same cap and upstream idle
timeout. Every API and web response carries `X-Content-Type-Options: nosniff`,
`X-Frame-Options: DENY` and `Referrer-Policy: no-referrer`. `gokata serve`
warns when bound non-loopback without auth; `gokata-web` warns on any
non-loopback bind because it has no auth of its own.

**Performance guards (0.8.8).** In-package `testing.B` benchmarks cover request
building/response decoding/dry-run logging (`httpx`), YAML parsing/model
redaction (`suite`), in-memory `lint.Run`, graph projections, web page
rendering and cached `serve` journey/coverage endpoints. `serve` caches
journey and coverage bytes by SHA-256 of the JSON-encoded model and
invalidates both entries when the model changes. `store.MaxArtifactBytes` and
`events.MaxLogBytes` cap each stored artifact and NDJSON log at 16 MiB:
oversized artifact writes fail before transferring data, oversized existing
artifacts fail before loading the body, `EmitEvent` drops further events after
one diagnostic, `Append` refuses an over-cap append, and `Merge` truncates
sorted output at the cap. `gokata serve --pprof` opts into
`/debug/pprof/` on the API mux (off by default, behind the normal auth and
security headers).

---

## 7. Linter / IDE integration

| Layer | Deliverable | Effort | Gives |
|---|---|---|---|
| 1 | `scenario.schema.json` + `$schema` line | tiny | structure, unknown keys, typos — **every IDE immediately** |
| 2 | `gokata lint` (= `mode=validate`) = **AST pass** (mirror of Ginkgo's `ginkgo/outline`) + **registry pass** | small | conditions, dataflow, fixture keys, convention lints (§4.3) — all static |
| 3 | `gokata-ls` LSP | later | autocomplete `endpoint`/`condition`, go-to-keyword; rename deferred |

Layer 1 is generated **from the suite-model types**, so schema and parser can never
drift apart. Layer 2's AST pass reuses the same extraction that feeds the model's `
keywords[]`, so lint results and the graph can never disagree.

---

## 8. CLI (one binary, verbs = modes)

```
gokata lint   [--json] [--scenarios DIR] [--steps DIR] [--config FILE]  # mode=validate
gokata astx   [path]                     # static keyword extraction (tooling verb)
gokata suite  [path] --events F --steps DIR   # suite model, optionally enriched
# Emits are environment variables (GOKATA_EMIT), not a `scan` verb:
#   GOKATA_MODE=scan GOKATA_EMIT=graph,mindmap,dataflow,coverage,dashboard,events,suite
gokata gen    [--scenarios DIR] [--out FILE] [--package NAME]  # generate Ginkgo registrations
gokata serve  [--addr 127.0.0.1:8080] [--binary PATH | --repo URL | --projects FILE] [--workspace DIR] [--suite-pkg PKG] [--data-env ENV] [--run-timeout DUR] [--max-run-timeout DUR] [--kill-grace DUR] [--concurrency N] [--max-procs N] [--model-refresh DUR] [--retain-runs N] [--retain-age DUR] [--retain-interval DUR] [--dev] [--pprof]
# --projects FILE: several repositories, each with suite_pkg and auth; --repo stays one project named "default"
gokata-web    [--addr 127.0.0.1:8081] --api http://127.0.0.1:8080   # separate console
gokata run    --binary PATH [--mode real|dry|scan] [--filter F] [--data-env ENV] --store DIR
gokata report [runId] [--format json|junit|markdown|html] [--out FILE]
gokata gate   [runId] [--min-pass-rate 0.95] [--max-failures N] [--max-flakes N] [--require-pass=false] [--json]
                                            # exit 3 when the policy fails, 1 when the run cannot be read
gokata import openapi --spec FILE --service NAME [--steps DIR] [--out FILE] [--force] [--strict]
                                            # scaffold success scenarios; unknown endpoints are findings
gokata demo init [--dir DIR --module PATH] # scaffold a client suite (tooling verb)
gokata prune  [--workspace DIR] [--older-than 168h] [--dry-run]
                                            # remove stale checkouts and build dirs; keeps the mirror
gokata doc    [--out DIR] [--check]         # generate gokata.yml docs from config/config.go
```

`run-tests.bat` becomes a thin shim over `gokata run` (or is deleted once CI
migrates). The mode verbs map onto the modes — **no hidden fifth mode.**
`run` executes a suite binary; `report` is a pure derived view over stored run
data; tooling verbs (`gen`, `astx`, `suite`, `demo`, `doc`) do not execute a
mode.

---

## 9. Visualization roadmap (the "lots of visualization later")

All views are renderers over the suite model + events — no new data sources.
`graph/` owns the projections (`Journey`, then `Mindmap`, dataflow, coverage);
`graph/render/` owns the shipped formats (mermaid, mindmap/markmap, JSON,
dataflow, coverage). A
projection takes `suite.Model` and returns types with stable ids; a renderer
walks only those types, so adding a format never touches capture or the model.

1. **Journey graph** (exists): `nodes`/`edges`, cross-service hops dashed red.
   Scenario `labelGroups` carries namespace → values (D10) so views filter
   generically without hardcoding client label names.
2. **Mind map** (exists): tree `service → endpoint → condition → {asserts, requires, produces}`.
   `graph.BuildMindmap` uses `keywords[]` as the tree; scenario steps only add
   condition-specific dataflow where a keyword has no branch. Render targets:
   mermaid `mindmap` (`MINDMAP_OUT`) and markmap markdown (`MARKMAP_OUT`).
   OPML stays on the roadmap.

3. **Dataflow view** (exists): context keys between writers and readers, plus
   the captured `login ──token──▶ get-product` edges in `DATAFLOW_OUT`.
4. **Run console** (0.6.12): `gokata-web` renders the persisted event timeline
   and report links from REST; it holds no store. Non-terminal run pages load
   one external `/static/live.js` that follows `/runs/{id}/events` (same-origin
   SSE proxy) and stops when the stream closes; terminal pages stay script-free
   and there is no auto-run loop or inline script (0.7.6). The journey page is
   a dark coverage-gap map over `GET /v1/suite/journey` + `GET
   /v1/suite/coverage` (0.7.7): flows are scenarios, shared step nodes are
   laid out in layers, the side panel lists suite-only gaps (unreferenced
   conditions/keywords/keys, steps without assertions), and labels/service
   filters group flows; no production-traffic claim is made. With several
   configured projects the console offers a project switcher (`?project=` sets
   a cookie, so page links stay simple), and a `ref` filter on runs/trend/flakes
   (1.1.6). Suite pages now follow that selection: `?project=` loads the
   project's model from its `branch`, cached by commit (1.3.3), and with no
   cookie the first configured project is shown.
5. **History / trend** (0.5.1–0.5.2): runs over time from stored reports; pass
   rate per label, flake detection (same scenario passing and failing across a
   bounded window of runs). Pure `trend/` projections; no stored aggregates.
6. **Coverage** (exists): which keywords (`K002`) and implemented conditions
   (`K008`) no scenario reaches, and which produced keys are never read
   (`K003`) — `COVERAGE_OUT`.

Scenario step assertions come from the keyword branch matching the step's
condition (falling back to the keyword rollup), so a graph never shows the
`invalid-credentials` checks on a success step.

### 9.1 Report pipeline — designed from the start (D12)

```
raw run data (ginkgo JSON array or object + events + suite model) ──▶ Store ──▶ normalize ─▶ RunResult
                                                                        │
              ┌────────────┬────────────┬────────────┬─────────────────┘
              ▼            ▼            ▼            ▼
           json*         html         junit xml …               ← renderers, plugins
        (default = ginkgo's own; PDF deferred; the client chooses)
```

- **Data ≠ presentation.** The Store keeps the *raw* Ginkgo JSON + events;
  every report is a **derived view** — re-renderable at any time (new format,
  new template) **without re-running a single test**. Change your HTML
  template in month 6, re-render last month's runs.
- **Default stays Ginkgo's JSON** — zero work, already produced by the runner,
  understood by CI. Everything else is opt-in.
- **Templates are client config** (neutrality §2.4): the framework ships a
  plain default HTML layout; clients override it by path via
  `plugins.report.templates.html` in their suite repo. Layout and branding are
  *their* territory, not framework code.
- **One format registry, same pattern as `graph/render`**: `report.Register`
  adds *new* formats; built-in html/markdown layouts are replaced via
  `RegisterHTMLTemplate`/`RegisterTemplate` or `plugins.report.templates.*`.
  `?format=` selection in REST/MCP uses `report.HasFormat`/`ContentType`.
  `report:html` as a CLI emit is not plumbed; `GOKATA_EMIT` only parses the
  suffix today.
- **JUnit XML is a first-class default** — GitLab/Jenkins/GitHub Actions all
  ingest it; it's how run history lands in CI dashboards for free.

---

## 10. Phases

| Phase | Deliverable | Unblocks |
|---|---|---|
| **0** | This contract + glossary + suite schema sketch | — |
| **1** | `suite/` parser + `astx/` + `registry/` + `mode=validate` (`gokata lint`) — *skeleton, renames and version layer already shipped ahead in `v0.0.2`* | parsing, mind map, IDE schema |
| **2** | `mode=scan` + `--emit` (port `graph_test.go`, add mindmap) | visualization experiment |
| **3** | `gokata serve`: state machine + subprocess executor + SSE | web console, CI trigger, KRE replacement |
| **4** | Scenario editing API + LSP + MCP tools | agentic authoring loop |
| **5** | History/trend + coverage matrix | reporting product |
| **6** | Real-Ginkgo runs, client scaffold, CLI verbs, workspace runner, web console, container deploy, runner-owned events, client-owned fixtures | stable client-suite use; released as `v0.6.0` |
| **7** | Compatibility fixes, `store/sqlite` hygiene, workspace templates, runner states, W103/W104, live SSE, coverage-gap journey console | single-module decision recorded; released as `v0.7.0` |
| **8** | Client layer (`httpx/request`, `httpx/response`, configured `httpx`), strict top-level `validate`, Ginkgo parity, security/performance hardening, config completeness | released as `v0.8.0` |
| **9** | shadcn-style templ console pass and small deployment tweaks | released as `v0.9.0` |
| **10** | Schema freeze (`v1.0.0`): real shadcn-templ components + Tailwind v4 CSS, deprecated aliases removed, migration guide, contract tests, user-facing changelog/release notes | strict SemVer from `v1.0.0` |
| **11** | Multi-repo runner (`v1.1.0`): `serve --projects` with per-project git auth and branches, repo-keyed workspace, project/ref filters, console switcher | released as `v1.1.0` |
| **12** | Run supervision (`v1.2.0`): deadlines and process-group termination, live extension, phase timings, supervisor with `--concurrency` and async trigger, `/v1/queue`, `/readyz`, `/metrics`, drain | released as `v1.2.0` |
| **13** | Run operations (`v1.3.0`): scheduled retention, `gokata prune`, quality gates, per-project suite models, OpenAPI scenario scaffolds | released as `v1.3.0` |
| **14** | Run operations II (`v1.4.0`): store-side paging and counters, parallel runner via the suite-pinned Ginkgo CLI, prune mtime safety and `stderr.txt` artifacts | released as `v1.4.0` |
| **14.1** | Configuration enhancements (`v1.4.1`): database connection pooling, enhanced HTTP transport, service host configuration, keyword kind registration | released as `v1.4.1` |
| **14.2** | Patch releases (`v1.4.2`–`v1.4.6`): docs generator, prune safety, Ginkgo v2.40.1 + CI split, run scope recording + W110 lint, mobile console snapshots | released as `v1.4.2`–`v1.4.6` |
| **14.3** | Review fixes (`v1.4.7`): provider merge set-field semantics, service host failover by priority + per-host timeout, transport default, gate filter reporting | released as `v1.4.7` |
| **15** | *Candidate (`v1.5.x`, not scheduled)*: client-registered keyword kinds (B1 — database, external gateway, web) | `v1.5.x` if promoted |

Each phase ships independently usable; nothing before phase 3 requires the
runner. Phase progress is tracked by the unit tables in §10.2.

### 10.1 CI layout (two workflows)

| Workflow | Trigger | Jobs |
|---|---|---|
| `ci.yml` | push + PR → `main` | `test`: gofmt · build · vet · `go test -race` (dry-run) · benchmark smoke (`-benchtime=1x`, no timing gate) · dogfood `suite` → `astx` → `lint` · templ drift; `parallel-suite`: the reference suite under `ginkgo -procs=2`, asserting the merged event stream covers every registered scenario; `container-smoke`: build both image targets and run a SHA-based suite |
| `release.yml` | milestone tag `v*` pushed by hand *(Stage B adds `*/v\*`)* | re-test → `gh release create --generate-notes` (source-only; `--prerelease` only for `-rc`/`-beta` tags) |

A merge produces one `ci` run. A tag produces one `release` run. Merges are not tagged automatically.

- **Tags are made by hand.** Units ship as small pre-releases
  (`git tag -a v0.2.0-rc.1 -m "0.2.1" && git push origin v0.2.0-rc.1`); the
  phase closer is a plain tag (`v0.2.0`) with the detailed notes. Merges stay
  untagged; pin commits with Go pseudo-versions until suite repos exist
  (phase 3).
- **Release notes are short** — highlights plus the install line, edited on the
  release page. `--generate-notes` only provides the starting skeleton.
- **Binaries are built by the consumer**, the Go way:
  `go install github.com/denisaditya0/gokata/cmd/gokata@vX.Y.Z`. No
  cross-compiled assets are attached to releases (that is an app convention,
  not a library one). Phase 3 still adds a **container image for the runner**,
  since `serve` is deployed, not installed.
- The linter-in-CI job doubles as the **acceptance gate for the whole
  product**: if `gokata lint` can't pass on `examples/reference-suite`, no
  release ships.

### 10.2 Patch roadmap (ordered merge units)

> Unit labels are ordered work items, not tags. Unit tags are pre-releases
> (`v0.2.0-rc.N`); the phase closer (`v0.2.0`) carries the detail. Every unit
> must leave `main` releasable; the gate is what proves it.

#### Phase 1 — `v0.1.x`: lint core

> The skeleton (package split, renames, `suiteVersion`, redaction, CI) shipped
> **ahead of the phase as `v0.0.2`** — see §2.6. Patches below start at the
> suite model.

| Patch | Delivers | Acceptance gate |
|---|---|---|
| **0.1.1** | `suite/` types (Scenario/Step/Keyword + `labels:` map per D10); YAML→model parser; generated `scenario.schema.json` (linter layer 1); `--emit suite` | reference scenarios parse + schema-validate |
| **0.1.2** | `astx/`: `Execute*` endpoints, literal `case` conditions, `Set/Get/TD*` keys, `Validate*` literal args, `file:line`; `RegisterConditions` override; **K006 raw-`Expect` detection** | extraction matches a hand-audit of `auth`+`products` |
| **0.1.3** | `gokata lint` verb; K-series (K001–K007) + static E/W subset; text + JSON findings; exit codes | seeded faults (typo'd condition, unknown service, raw `Expect`, missing producer) all caught |
| **0.1.4** | `gokata.yml` client config: label namespaces, `enum`/`pattern` validation, historical `runContext` marker (now top-level `run_context`), `labelIndex` | unknown namespace/value errors *list the valid set* |
| **0.1.5** | dogfood CI gate: `suite` → `astx` → `lint` on every push (the repo's own `scenarios/` + `tests/` are the reference suite while monorepo); README CLI docs | **CI green including dogfood → phase 1 done** ✅ |

#### Phase 2 — `v0.2.x`: scan & visualization

| Patch | Delivers |
|---|---|
| **0.2.1** | mode/emit plumbing: env flags → `mode` enum + `--emit` (D1) |
| **0.2.2** | scan capture → model enrichment: asserts/requires/produces onto `keywords[]`, per-scenario deps (redacted) |
| **0.2.3** | journey graph render (port `graph_test.go` → `graph/` + `render/`) |
| **0.2.4** | mindmap render (mermaid `mindmap` + markmap) |
| **0.2.5** | dataflow view + coverage matrix (`K002`/`K008`/`K003`) |
| **0.2.6** | dashboard data contract: `--emit dashboard` writes `web/journey.json` from the projection; CI regenerates it and fails on a stale sample | ✅ zero manual steps; gate enforced in `ci.yml` |

#### Phase 3 — `v0.3.x`: runner, store, serve

| Patch | Delivers |
|---|---|
| **0.3.1** | run state machine (§5.1) + Executor port + workspace (git fetch/worktree) + per-SHA build cache |
| **0.3.2** | Store port + filesystem impl + retention policy |
| **0.3.3** | secrets injection (`${VAR}` from env / mounted secret files) |
| **0.3.4** | REST: `/suite`, `/lint`, `/runs`, SSE from Store, idempotency (Queue port default) |
| **0.3.5** | report pipeline: `RunResult` normalize + `json`/`junit` renderers + client templates (D12) |
| **0.3.6** | runner container image; optional `basic` auth plugin (D5) |
| **0.3.7** | `web/` dashboard rewritten with **a-h/templ**, served by `gokata serve` from the graph projections — no hand-written HTML or client-side JS; adds a `templ generate` step to CI |

*Gate: a run triggered from CI/REST executes end-to-end, streams to the live
console, and persists artifacts.*

#### Phase 4 — `v0.4.x`: authoring surface

| Patch | Delivers |
|---|---|
| **0.4.1** | scenario write-back API (`POST /scenarios`, lint-on-save) |
| **0.4.2** | schema export + IDE integration docs |
| **0.4.3** | `gokata-ls` LSP: autocomplete `endpoint`/`condition`, go-to-keyword |
| **0.4.4** | MCP tools: `list_steps`, `validate`, `dry_run`, `trigger_run`, `get_report` |
| ~~**0.4.5**~~ | ~~tracker plugin — Jira reconciliation lint (B4)~~ — **deferred** beyond v0.4.0 (maintainer decision, 2026-12-14); phase 4 closes at 0.4.4 |

MCP stdio is newline-delimited JSON (unlike LSP's `Content-Length` framing);
its tools call `serve.LocalRunner` in-process and read reports from the Store.

*Gate: an agent authors → validates → dry-runs a new scenario unattended.*

#### Phase 5 — `v0.5.x`: history & hardening

| Patch | Delivers |
|---|---|
| **0.5.1** | Store SQLite + `/runs` history endpoints |
| **0.5.2** | trend/pass-rate views + flake detection |
| **0.5.3** | HTML report renderer (client templates); PDF deferred to a later decision |
| **0.5.4** | security audit: free-text/URL redaction, generic 500s, loopback bind, subprocess auth-env scrub, `govulncheck` + Go 1.27.5 toolchain bump — fixes land in this unit |
| **0.5.5** | performance audit: benchmarks, `go test -race`, 1000-run history query timing — hoisted redaction snapshots, SQLite `created_at` index, shorter FS list lock, bounded trend reads |

*Gate: 1000-run history queryable and fast; security and performance reviews clean.*

#### Phase 6 — `v0.6.x`: real-Ginkgo compatibility

| Patch | Delivers |
|---|---|
| **0.6.1** | `report.Normalize` accepts Ginkgo v2's JSON array (and legacy single-object) reports, so `/report`, MCP `get_report` and spec-level trend/flakes work on real runs |
| **0.6.2** | `gokata demo init` scaffolds a client suite with a real HTTP keyword and framework validators |
| **0.6.3** | `Normalize` skips Ginkgo's nameless setup/teardown spec reports |
| **0.6.4** | `gokata demo init` generates a `.gitignore` for runs, stores, events and binaries |
| **0.6.5** | REST/MCP reject `procs > 1`; remove invalid `--ginkgo.procs` flag from the subprocess |
| **0.6.6** | generated `.gitignore` covers all emitted event, report and diagnostic artifacts |
| **0.6.7** | generated hooks capture and merge events from all Ginkgo parallel processes |
| **0.6.8** | generated README/data-hook guidance: YAML vs Ginkgo surfaces, single or per-service fixtures, `reports/` folder |
| **0.6.9** | `gokata demo init` scaffolds three services (demo/user/product) with parallel-safe hooks for a realistic client trial |
| **0.6.10** | `gokata run` and `gokata report` CLI verbs: execute a suite binary and render stored runs (including HTML) |
| **0.6.11** | `serve --repo` wires `workspace/`: ref → full SHA → checkout → cached build → run in checkout |
| **0.6.12** | standalone `gokata-web` TestOps-style console over REST: journey, runs, run detail, report proxy, trend, flakes, scenarios, author form; `serve` drops its dashboard and adds `/v1/suite/journey` |
| **0.6.13** | two Docker targets (`gokata` runner, `web` console), compose stack, deployment guide and a SHA-build container smoke with a dependency-free fixture suite |
| **0.6.14** | `GET /v1/suite/keywords` and `GET /v1/scenarios` pass through the same redaction boundary as the suite model and journey |
| **0.6.15** | runner-owned suite events and parallel merge; lazy mode/fixtures in `checks`/`state`; generated hooks reduced to client concerns; `events.owner` and `data.source` options |
| **0.6.16** | phase-6 contract reconciliation before the closer: full REST redaction, run-labels redaction, MCP config/DSN, container mount, documented CLI/event/fixture contracts |
| **0.6.17** | dev rebuild: `--dev` keys the binary cache by working-tree content, REST source status/rebuild, web dev panel, `W107` YAML↔Go drift lint |
| **0.6.18** | YAML-authoritative codegen: pure `codegen/` renderer and `gokata gen`; `demo init` emits generated registrations |
| **0.6.19** | `authoring.source: yaml\|go`; AST loading of `RunScenarios` for Go-authoritative suites; `demo init` ships no scenario YAML; fixtures confined to `tests/data` |
| **0.6.20** | editor integration: `demo init` ships `.zed/tasks.json` (`gokata: lint suite`, `gokata: suite model`); Zed tasks run via `task: spawn` with the CLI on PATH |
| **0.6.21** | `state.DataProvider` seam; fixture blocks selected by `fixture`/`data` labels, explicit key, or name; generated scenarios carry no `Data` |

*Gate: a client suite built from the published module produces a rendered report and spec-level history from its own Ginkgo JSON.*

#### Phase 7 - `v0.7.0`: compatibility fixes, dependency hygiene, console

| Patch | Delivers |
|---|---|
| **0.7.1** | `gokata version` resolves the module build-info tag for `go install ...@tag` when not ldflags-stamped |
| **0.7.2** | `store/sqlite` subpackage; `store` stays stdlib-only; binaries blank-import the sqlite backend; dependency guard test |
| **0.7.3** | workspace runs persist the checkout's `plugins.report.templates` per run; serve/MCP/CLI apply them |
| **0.7.4** | `serve.LocalRunner` drives the §5.1 state machine and persists intermediate statuses |
| **0.7.5** | lint `W103` (explicit `data:` key) and `W104` (TD* read with no fixture selector) |
| **0.7.6** | live SSE in the web console: same-origin `/runs/{id}/events` proxy + self-hosted `live.js`; terminal pages stay script-free |
| **0.7.7** | coverage-gap journey console: `GET /v1/suite/coverage`, dropdown toolbar, pan/zoom Sankey bars, service columns (SCC-aware), clickable dialog, highlight/dim, subtle backward hops, complex fixture |
| **0.7.8** | closer docs reconciliation, smoke, `v0.7.0` |

*Gate: existing suites and deployments keep working; version reports its tag;
`store` has no third-party deps; journey console renders the complex fixture
and live run events update through the SSE proxy.*

#### Phase 8 - `v0.8.0`: client layer, parity, hardening

| Patch | Delivers |
|---|---|
| **0.8.1** | `httpx/request`: pure chainable request builder with headers/query/cookies/auth/JSON/form/multipart/raw and error-returning `Build`; removes `httpx.BuildRequest` |
| **0.8.2** | `httpx/response`: pure `Response` value, typed `Decode`, JMESPath `Query` helpers and 10 MiB default read cap |
| **0.8.3** | `httpx.Client`: config/env mapping, retry policy (429/5xx, `Retry-After`, jitter, idempotent-only), per-request timeout, TLS/proxy/jar, signing hook, redacted logs, body-read and transport fallback robustness |
| **0.8.4** | Response validators add header/contains/regex/length/latency/schema/`Eventually`; real-run assertion events; dry-run stub fidelity |
| **0.8.5** | Ginkgo parity: `By` per step, `Ordered`, YAML before/after/defer hooks, stored seed, flake attempts, `GinkgoWriter` console capture |
| **0.8.6** | Security hardening: open-bind warning, console CSRF tokens, run/rebuild rate limits, SSE cap/idle timeout, shared ref validation, frame/referrer headers |
| **0.8.7** | Top-level `validate` package (no shim); strict cached JSON Schema Phase A over raw JSON; direct Gomega assertions through `checks`; strictness/deadline fixes |
| **0.8.8** | Performance guards: benchmarks, journey/coverage cache by model hash, 16 MiB artifact/log caps, opt-in `serve --pprof` |
| **0.8.9** | Config completeness: `gokata.yml` client policy (retry timing, log, body cap, cookies, proxy, TLS), optional `base_url`, `service_base_urls`, resolver hook and strict validation |
| **0.8.10** | Closer: DESIGN/repo-map/decisions reconciliation, demo scaffold pin `v0.8.0`, smoke, `v0.8.0` |

*Gate: a client suite built from the published module uses the configurable
client policy and strict assertions, runs with full Ginkgo parity, and passes
the security/performance gates.*

#### Phase 9 - `v0.9.0`: console pass and deployment tweaks

| Patch | Delivers |
|---|---|
| **0.9.1** | Shadcn-style design foundation: tokenized CSS, sidebar shell with SVG icons and active nav, page header/badge/empty/alert primitives (`web/templ/ui.templ`); CSP stays self-hosted and script-free |
| **0.9.2** | Console page pass: journey coverage-gap map, runs, run detail, trend, flakes, scenarios, author, dev source and error pages use the shared components while preserving filters, report links, live SSE hooks and node dialogs |
| **0.9.3** | Deployment tweaks: unauthenticated `GET /healthz` on API and web, compose healthchecks with `web` waiting for a healthy API, `init`, `no-new-privileges`, `cap_drop: ALL`, `--wait` deployment guide |
| **0.9.4** | Closer: DESIGN/README/AGENTS reconciliation, demo scaffold pin `v0.9.0`, smoke, `v0.9.0` |

*Gate: console pages remain server-rendered and script-free apart from
`flow.js`/`live.js`, keep CSP and security headers, all pages render the same
REST data, and the compose stack reports healthy with the hardened containers.*

#### Phase 10 - `v1.0.0`: schema freeze

- **1.0.1** Console on real shadcn-templ v2 components (`web/components/`,
  `web/utils/`) with Tailwind v4 CSS compiled from `web/assets/css/` to
  `web/static/app.css`; static sidebar keeps client script surface to
  `flow.js`/`live.js`.
- **1.0.2** Deprecated aliases removed: `suite.S`, `Scenario.Env`/`Project`,
  `suite/labels.go`, journey `projects`/`envs`, legacy flags
  (`LIST_MODE`, `DRY_RUN`, `GRAPH_MODE`, `EVENTS_FILE`).
- **1.0.3** Schema + REST freeze pinned by `suite/schema_freeze_test.go`,
  `serve/contract_test.go` and `scenario.schema.json`; migration guide
  `docs/migration-v1.0.0.md`, `CHANGELOG.md`, `docs/release-notes/v1.0.0.md`.
- **1.0.4** Closer: DESIGN/README/AGENTS/`web/README.md` reconciliation, demo
  pin `v1.0.0`, CI CSS/templ drift checks, smoke, `v1.0.0`.

*Gate: suite schema + REST `/v1` frozen; from here breaking changes = major
(D13).*

#### Phase 11 - `v1.1.0`: multi-repo runner (additive)

- **1.1.1** Run identity: `project`, `repo`, `ref` on `store.Run`; the requested
  ref and the resolved commit are separate fields.
- **1.1.2** Workspace keyed by repository (`mirror/<repo>.git`,
  `checkouts/<repo>/<sha>`, `bin/<repo>/<sha>/<pkg>`) with per-repo locks;
  credential userinfo and query parameters never reach the recorded URL.
- **1.1.3** `serve --projects FILE`: per-project repo, branch, suite package and
  `auth` (`ssh_key_file` or `token_file`/`token_env` through `GIT_ASKPASS`); git
  credential variables are stripped from the checkout build and the suite
  subprocess.
- **1.1.4** `ref` accepts a branch or tag; a named ref always refetches and
  resolves with `--end-of-options`; `GET /v1/projects/{p}/refs`.
- **1.1.5** Store filters (`project`, `ref`), idempotency keys namespaced by
  project, trend/flakes scoped to a project's branch; SQLite persists identity.
- **1.1.6** Console project switcher (cookie) and `ref` filter on runs/trend/
  flakes; per-project suite models stay deferred.
- **1.1.7** Closer: handoff, release notes, CHANGELOG, DESIGN/README/AGENTS
  reconciliation, demo pin `v1.1.0`, `v1.1.0`.

*Gate: one process serves several repositories; every `/v1` change is additive
against the `v1.0.0` contract tests; a checkout's `gokata.yml` cannot name a
project or a repo URL.*

#### Phase 12 - `v1.2.0`: run supervision

- **1.2.1** Deadlines (`--run-timeout`, project/request `timeout`), reachable
  `timed_out`, SIGTERM→grace→SIGKILL process group, `timeout.txt`.
- **1.2.2** `POST /v1/runs/{id}/deadline`, `timings.json` (provisioning/build
  detail, setup/execute/teardown from the report, slowest specs).
- **1.2.3** Supervisor: `--concurrency`, per-project caps, async trigger,
  panic recovery, boot reconciliation, `/v1/queue`, `/readyz`, SIGTERM drain.
- **1.2.4** `GET /metrics`: up, runs by project/status, queue gauges.
- **1.2.5** Console says when journey/scenarios render the server-local model.
- **1.2.6** Closer: handoff, release notes, CHANGELOG, DESIGN/README/AGENTS,
  demo pin `v1.2.0`, `v1.2.0`.

*Gate: a hung suite ends as `timed_out` and releases its slot; a trigger with
`--projects` returns before the run finishes; a restart leaves no non-terminal
run.*

#### Phase 13 - `v1.3.0`: run operations

- **1.3.1** `serve --retain-*` applies retention at boot and on a ticker;
  `gokata prune` removes stale checkouts/builds and keeps mirrors.
- **1.3.2** `gokata gate`: pass-rate, failure and flake policy over a stored
  run; exit 3 on violation.
- **1.3.3** `?project=` suite models loaded from `branch` and cached by commit;
  console follows the switcher, refs list in the runs filter.
- **1.3.4** `gokata import openapi`: scenario scaffolds with findings for
  unregistered endpoints.
- **1.3.5** Closer: handoff, release notes, CHANGELOG, DESIGN/README/AGENTS,
  demo pin `v1.3.0`, `v1.3.0`.

*Gate: retention removes only old runs and is opt-in; a gate violation exits 3
without changing the run; two projects serve different models; generated
scenarios parse and only claim endpoints that exist.*

#### Phase 14 - `v1.4.x`: run operations II (scale & ops)

Released as **`v1.4.0`** (includes store paging, parallel runs, and prune safety).

Released as **`v1.4.1`** (configuration enhancements: database and HTTP settings).

- **v1.4.0** Store-side paging and counters, parallel runs via the suite-pinned
  Ginkgo CLI, prune safety with mtime bump and bounded output, stderr.txt artifacts.
- **v1.4.1** Database configuration with named connections and connection pooling,
  enhanced HTTP transport settings, service host configuration with load balancing,
  keyword kind registration for different service types, `dbx/request` +
  `dbx/response` builders, and kind-agnostic assertions in `validate`
  (`Equal`, `Exists`, `NotEmpty`, `GreaterThan`, `Len`, `Field`, `FieldExists`,
  `Matches`, `JSONSchema`) that need no JMESPath expression.

*Gate: paged and scanned listings agree over 1,000 runs; a two-process run
yields one merged stream and one report; a crashed suite leaves a diagnosable
artifact; `prune` cannot remove a recently reused checkout.*

#### Phase 15 — `v1.5.x` (candidate, after phase 14)

**Not scheduled.** Promotes B1 from §12 if client demand warrants it:
client-registered keyword kinds (`database`, `external gateway`, `web`) passed
to `RegisterServiceSteps` via `Kind(...)`, with lint and mind map grouping by
whatever kinds are registered. The framework still ships `http` only (D9, B1).

---

## 11. Decisions — all closed

**No design decisions remain open.** Anything not pinned here is *deferred to
its phase*, not undecided — see the table at the end of this section.

| # | Decision | Rationale |
|---|---|---|
| D1 | **`scan` and `dry` are separate aliases** of the same non-real execution path; artifacts are selected by `GOKATA_EMIT` | both words are searched by humans and agents; intent differs (explore vs rehearse) |
| D2 | **One scenario file per feature/service** (`scenarios/products.yml`) | feature-level review, low file churn, future home for `Background:` |
| D8 | **Client-owned data provider** selects fixtures by `fixture`/`data` labels, explicit `data:` key, or scenario name (0.6.21 revised the original `data:`-only decision) | renaming a scenario need not break fixtures when a label or explicit key is used; W106 checks keys |
| D3 | **Monorepo now → split when Stage B earns it** (deferred at phase 7, still after phase 8; see §2.6) | fast atomic schema churn during prototyping; the runner needs a clone boundary anyway. Split-proofing rules in §2.3 |
| D4 | **Store is a port with an adoption ladder**: filesystem → SQLite (local) → database → S3/object, each added as a plugin *when needed* | `fs` covers phase 3; SQLite ships at 0.5.1; DB/S3 beyond v0.5.x when scale demands — no premature infrastructure |
| D5 | **Auth is an adapter-level plugin, default = none** (basic/token/mTLS added later, config-selected) | runs are internal by default; auth is deployment-specific middleware, never core logic |
| D6 | **Parallel by default; scenarios opt out with `serial: true`** (costly shared resources, stateful sandboxes, order-dependent side effects). A run-level `procs` knob is deferred; REST/MCP reject `procs > 1` (0.6.5) | Ginkgo already models this (`Serial` decorator); authoring rule: if scenarios depend on each other's *output*, merge them into one scenario with two steps — lint pushes that way instead of growing cross-scenario ordering |
| D7 | **Phase-1 renames: `S` → `Scenario`, `ctx` → `state`** (deprecated aliases dropped at `v1.0.0`) | both are exported public-API nouns; phase 1 rewrites the module anyway, so renaming is free *now* and a breaking change forever after. One-letter types don't survive an SDK/LSP/MCP; `ctx` collides with Go's `context.Context` idiom |
| D9 | **Neutral core: zero company vocabulary in the framework.** All namespaces (`stage`, `ticket`, `tier`, `team`, …) are client-declared in `gokata.yml` and validated by the linter (§2.4) | the same binary must serve any client; adding a stage/team/axis is config, never a framework change |
| D10 | **Label shape: `service:` as a sibling field (structural) + everything else under a `labels:` map** | consequence of D9 — the v1 scenario schema names no company vocabulary; filter chips render from `labelIndex`; one shape to parse, validate and render |
| D11 | **Detail extraction via basic AST** (`go/parser` + `go/ast` over `steps/**/*.go`), `RegisterConditions(...)` as explicit override for non-literal cases; lint runs two passes — `K` (detail) + `E`/`W` (scenario reference) | precedent: Ginkgo's own `ginkgo/outline` is pure AST. Static extraction = conditions, dataflow keys, fixture keys, source positions, convention lints with zero execution; declarations cover the un-analyzable; scan still captures computed values |
| D12 | **Reports are derived views** (§9.1): Store persists *raw* run data (Ginkgo JSON + events); renderers are plugins (`json` default → html/pdf/markdown/JUnit); **templates are client-overridable files** | change format or template without re-running tests; CI gets JUnit XML for free; branding stays client-side per §2.4 neutrality |
| D13 | **Three version axes** (§2.6): module semver (single `go.mod` until Stage B), `suiteVersion` (wire format, store history must stay readable), REST `/v1` | "runner v1.1 needs core v2.4" = a `require` line when split earns its keep; data-version outlives code-version |
| D14 | **Prebuilt client and validation packages are config- and hook-driven.** `httpx/request`, `httpx/response`, `dbx/request` and `dbx/response` are pure; `httpx` and `dbx` own client policy from `gokata.yml` plus Go hooks (`Sign`, `BaseURLResolver`); top-level `validate` owns kind-agnostic assertions over Go values plus HTTP-specific adapters, routed through `checks` with strict JSON Schema Phase A | client suites do not copy-paste HTTP or assertion policy; one binary supports any service-to-origin mapping and any client-registered keyword kind; Phase B adapters stay deferred |

### Deferred — arrives with its phase (not undecided)

| Topic | Arrives | Default meanwhile |
|---|---|---|
| Store impl after SQLite (Postgres/S3/object) | beyond v0.5.x, driven by real scale pain | SQLite (0.5.1) |
| Multi-replica Queue (Redis/SQS) + Notifier (webhook) | beyond v0.5.x, driven by deployment pain | in-process semaphore, log line |
| Auth plugin flavor (token / mTLS; basic shipped 0.3.6) | beyond phase 8, driven by deployment exposure | basic optional, default none |
| Validation Phase B: OpenAPI adapters, schema registries, JSON Pointer extraction, typed decode ergonomics, GJSON | beyond v0.8.x, driven by suite demand | strict JSON Schema Phase A + direct Gomega assertions (0.8.7) |
| `--procs` default & per-suite caps | phase 3 executor tuning | Ginkgo default |
| **Runner engine: hand-rolled lifecycle vs embed `go-workflows`** (own fork: durable execution, scheduler, retries, PG store) | phase 3 spike | hand-rolled state machine (§5.1) |

---

## 12. Backlog — candidates, not commitments

Sourced from reverse-engineering the company's live Katalon template (18,239
test cases, 628 services, 5 suites, 8 profiles) plus the industry tagging
survey. **Nothing here is scheduled** until promoted into §10.

| # | Candidate | Origin | Neutrality note |
|---|---|---|---|
| B1 | **Keyword kinds** beyond HTTP (database, external gateway, web) — *`v1.5.x` candidate after phase 14, not scheduled* | `Test Cases/Steps/{Service,ExternalService,Database,Web}` | Framework ships **`http` only**. Kinds are *client-registered* (`RegisterServiceSteps("oracle-billing", Steps{}, Kind("database"))`), never a fixed enum — DB assertion is a **company E2E practice**, not an API-testing axiom. Mind map and lint group by whatever kinds exist. |
| B2 | **Scenario composition** — `execute <service> scenario - <name>` | glossary grammar pattern 5 | neutral; unblocks shared flows / `Background:` |
| B3 | **Pre / Main / Post step groups** | `executePreTest / executeMainTest / executePostTest` | neutral; maps to setup → verify → teardown; renders as sections in mind map + console |
| B4 | **Tracker reconciliation lint** *(deferred beyond v0.4.0)* (scenario must exist as a Jira Test issue) | `TestSuiteUtil.getListJiraScenario` JQL exact-match, run-fails-if-missing | **client plugin**: only active if `gokata.yml` declares `tracker: {type: jira, …}`. Neutrality preserved — the framework ships no Jira knowledge. |
| B5 | **Naming-convention lints** (lowercase, `verb object with condition`, steps never labeled) | `TestSuiteUtil` lowercase rule + verb patterns | rules themselves are config-declared patterns, not hardcoded |
| B6 | **Data root precedence** (project → service → stage, env-prefix row filter) | `InternalData.getDataTest` 3 roots | legacy layout (`data/<mode>/<name>/<stage>`); current lazy loader uses `tests/data/<env>.yaml` and per-service files |

**Design nuance recorded (no decision needed):** the Katalon template
overloads *one* string — scenario filename = Jira Test summary = datatest key.
gokata deliberately separates the three jobs:

| Key | Job | Change impact |
|---|---|---|
| `scenario:` | display name / report identity | free to rename |
| `labels.fixture` / `labels.data` | primary fixture selector (0.6.21) | independent of the name |
| `data:` | explicit fixture key fallback (D8) | independent of the name |
| `labels.ticket` | traceability (B4, when enabled) | independent of both |

With a fixture/data label or explicit `data:` key, renaming the display text
breaks neither fixtures nor traceability. Without either, the default provider
falls back to the scenario name, so a rename changes the fixture key. `W103`
checks explicit `data:` keys, `W106` checks `fixture`/`data` labels, and `W104`
warns when `TD*` is read with neither selector nor a scenario-name block.

---

## 13. Working agreement (change control)

1. **Handoff before code.** No implementation starts without a brief stating:
   what the change does, which packages/modules it touches, files to be
   created/modified, the approach, risks, and how it will be verified.
2. **Review before commit.** Nothing is committed — and no tag/release is cut —
   until the change is presented as a *review package* and approved.
3. **Review package contents:** `git diff --stat`, notable decisions or
   deviations from the handoff, verification output (build/vet/test/CI), and
   the proposed commit message.
4. **Tags and releases follow the same rule:** proposed → approved → cut.
   (Automated patch tagging inherits approval of the push that
   triggers it: no push without review.)
5. **Ship a handoff file.** Each released change adds
   `docs/handoffs/vX.Y.Z.md` (template in that directory), committed with the
   change: verified state, what shipped, "do NOT redo", doc corrections, next
   unit. It replaces re-reading the conversation.
6. **Standing approval through phase 4** (maintainer, 2026-12-14): units 0.2.6
   through 0.4.5 may be committed and tagged without a per-unit human review.
   Automated gates and a review agent still run for every unit, and findings
   are fixed before tagging. One consolidated human review happens at the end
   of phase 4; anything found there is fixed in follow-up commits. The standing
   approval expires at `v0.4.0`.
