# Design proposal — multi-repo runner and ref selection (v1.1.0)

> **Status: accepted, in progress — 1.1.1 (run identity), 1.1.2 (repo-keyed
> workspace), 1.1.3 (project registry + auth), 1.1.4 (ref selection), 1.1.5
> (store filters, idempotency, trend scoping) and 1.1.6 (console switcher, ref
> filter) landed.** This is not a milestone handoff: per
> `docs/handoffs/README.md` the `v1.1.0` handoff is written at the tag in its
> five-section form. This document is the review artifact per DESIGN §13.
> Baseline: released `v1.0.0` (`7844a36`, phase 10 closed). Single Go module
> `github.com/denisaditya0/gokata` at the repo root. `/v1` and the suite schema
> are frozen (DESIGN §6, §4.2); additive fields and routes are allowed in v1.x.

## Problem

One `gokata serve` process runs exactly one repository. Five places pin it:

| Pin | Where |
|---|---|
| one runner, one repo URL | `serve/runner.go:52-54` |
| workspace root bound to one repo by a hash marker | `workspace/workspace.go:57-74` |
| cache paths carry no repo dimension (`checkouts/<sha>`, `bin/<sha>/<pkg>`) | `workspace/workspace.go:108,225` |
| one store, `store.Run` has no project field | `store/store.go:26-34` |
| one suite model and one projection cache per process | `cmd/gokata/main.go:189-198` |

Two asks, separable:

1. **Many repos, one runner.** Deploy N suites without N processes.
2. **Select a branch easily.** Today `POST /v1/runs` rejects anything that is
   not 7-40 lowercase hex (`serve/server.go:483-489`), so only a SHA works.

The second is independent and cheaper. Both are additive against the v1.0.0
contract; neither changes the suite schema, `suiteVersion`, or event format.

## Non-goals

- No Redis/SQS queue or multi-replica scheduling (DESIGN §11: still deferred).
- No Stage B module split (D3). This is the clone boundary D3 anticipated, not a
  repo split.
- No multi-project `--dev`: `SourceService` stays single-project
  (`serve/source.go:22-27`); `--dev` with more than one project is an error.
- No scenario-schema change. The registry is server config; `project` remains
  absent from authoring YAML (pinned by `suite/schema_freeze_test.go:38-41`).
- No raw repo URLs in requests. Not now, not with an allowlist flag.

## Design

### 1. Run identity

Split the current overloaded `SHA`. Today `postRun` writes `req.Ref` into
`run.SHA` (`serve/server.go:250`) and `Start` replaces it after resolution
(`serve/runner.go:150`), so a queued run cannot say what was requested, and once
resolved nothing distinguishes the request from the result. Add to `store.Run`:

| Field | Meaning |
|---|---|
| `Project` | history bucket; the registry name |
| `Repo` | normalized URL actually cloned (`workspace.normalizeRepo`, which strips credentials) |
| `Ref` | what the client asked for: `main`, `v1.2.0`, a full SHA |
| `SHA` | resolved full commit, written after `Checkout` |

Never persist a URL with userinfo or credential query parameters — use the
normalized form (`workspace.NormalizeRepo`), never the raw registry value.

### 2. Project registry — separate file, startup only

`serve --projects FILE`, a strict YAML read with `KnownFields(true)`:

```yaml
projects:
  core:
    repo: git@github.com:org/suite-core.git
    branch: main                    # default ref when a run omits ref
    suite_pkg: ./tests/scenarios
    auth:
      ssh_key_file: /run/secrets/core_deploy_key
  billing:
    repo: https://git.example.com/org/suite-billing.git
    suite_pkg: ./services/billing/tests
    auth:
      token_file: /run/secrets/billing_token
      username: x-access-token        # optional; this is the default
```

Keys follow `gokata.yml`'s snake_case; `suite_pkg` defaults to
`./tests/scenarios`. `auth` references a secret; the secret itself stays outside
the file.

- `ssh_key_file` sets `GIT_SSH_COMMAND=ssh -i <file> -o IdentitiesOnly=yes` for
  that project's git calls only. The path may be public; the key is not.
- `token_file` (or `token_env`) answers git's credential prompt through a
  `GIT_ASKPASS` helper, so the token never enters argv, the URL, the mirror
  config or the run record. It is read on each fetch, so rotation needs no
  restart.
- A `repo` carrying userinfo or credential query parameters is rejected at
  boot: use `auth` instead. `NormalizeRepo` strips them anyway, so a bypassed
  value still cannot reach the run record.
- Credential variables are stripped before the checkout build and the suite
  subprocess. `executor.inheritedEnv` and `workspace.withoutAuthEnv` drop only
  `GOKATA_AUTH_*` today; they must drop `GOKATA_GIT_*` and `GIT_ASKPASS` too, or
  a client suite can read the runner's git credential from its own process env.

- `--repo` remains valid and becomes one implicit project named `default`, and
  keeps its current single-key/agent behaviour.
- A project's `repo` is part of its identity. Changing it is a new project; run
  history never carries over silently. This is a stronger, clearer version of
  today's `bindRepo` marker.
- The registry is read only from the startup path. A checkout's `gokata.yml`
  keeps tuning only its own run (`runOptions.applyConfig`,
  `serve/runner.go:81-91,173-191`): events owner, data source, run context,
  report templates. It may not name a project or a repo URL.

Why a separate file and not a `projects:` key in `gokata.yml`: `config.Load`
uses `dec.KnownFields(true)` (`config/config.go:125`), so a server-only key in a
file that client CI also loads would make every older gokata binary fail to load
its own config.

### 3. Workspace keyed by repo

- `repoID = shortHash(normalizeRepo(url))`; paths become
  `mirror/<repoID>.git`, `checkouts/<repoID>/<sha>`,
  `bin/<repoID>/<sha>/<pkg>`.
- Delete the root marker check; the repo dimension is in the path.
- Replace `w.mu` / `w.buildMu` with a per-repo checkout mutex and a per-cache-key
  build mutex, so two repos do not serialize on each other.
- Existing workspace directories are not migrated. Re-deriving is lossless: the
  mirror refetches, the SHA-keyed build rebuilds, and the store is untouched.
  Document "use a fresh `--workspace` dir" in `docs/deployment.md`.

### 4. Ref resolution

- A commit ref keeps the fast path: `cat-file -e` in the mirror, fetching only
  when the object is missing.
- A branch or tag name is validated, **always refetched**, then resolved in
  order: `refs/remotes/origin/<name>^{commit}`, `refs/tags/<name>^{commit}`.
  Refetching every time is the point — a cached branch is a stale tip.
- Names are normalized (`refs/heads/x` and `origin/x` become `x`) and rejected
  when git would reject them: leading `-`, `..`, `@{`, `//`, a `.`-prefixed or
  `.lock` component, `HEAD`, whitespace, control characters, or more than 255
  bytes. Resolution passes `--end-of-options`.
- Fetch covers heads and tags, so a tag ref resolves in the same call.
- `ref` may be omitted when the project sets `branch`; without both, a workspace
  run requires one. The prebuilt-binary path never needs a ref.

### 5. Store routing

One `store.Store` for the whole server, filtered by `project` and `ref` in
`filterRuns` — not one store per project. A run's id is global, so
`GET /v1/runs/{id}` stays a single `Get`; retention, backup and the console's
cross-project view stay single-copy. The `Store` port does not change.

`GET /v1/runs/trend` and `/flakes` take the store's runs and narrow them: with
`?project=` and no `?ref=`, only that project's `branch` counts; with neither,
every run counts, as before. Idempotency keys are namespaced as `project|key`
(`serve/queue.go:31-63`), so the same CI retry key in two repositories creates
two runs. Without this, pass rate mixes `main` with every feature branch and
projects with each other.

The SQLite backend stores `project`, `repo` and `ref` as columns, migrated in
place for databases created before 1.1.1.

### 6. REST surface (additive, DESIGN §6)

```
GET    /v1/projects                    configured projects (no URLs unless asked)
GET    /v1/projects/{p}/refs           branches, tags, default branch (from the mirror)
POST   /v1/runs                        body gains optional "project"
GET    /v1/runs?project=&ref=          filters; omitted = all
GET    /v1/runs?project=&ref=          filters; omitted = all
GET    /v1/runs/trend?project=&ref=    scoped as above
GET    /v1/runs/flakes?project=&ref=
```

Defaulting rule: with one project, `project` may be omitted everywhere and
behaviour is identical to v1.0.0. With more than one, `project` is required on
writes and optional on reads. `serve/contract_test.go` runs a zero-project
server, so it must keep passing unmodified.

## Units

| Patch | Delivers | Gate |
|---|---|---|
| **1.1.1** | `Project`/`Repo`/`Ref` fields; stop overloading `SHA`; project label on runs | all existing tests green; run JSON additive |
| **1.1.2** | repo-keyed workspace, per-repo locks, wipe note | test: two repos, same SHA string, separate checkouts and binaries |
| **1.1.3** | `--projects` registry with per-project `auth`; `--repo` as implicit `default` | tests: single-project behaviour byte-identical; checkout config cannot add a project; credential vars absent from build and suite env |
| **1.1.4** | named refs: validation, always-fetch, `branch` default, `--end-of-options`, `/refs` | tests: branch advance is re-fetched, leading `-` rejected, tag resolves, default branch runs |
| **1.1.5** | store filters (`project`, `ref`), sqlite identity columns + migration, idempotency namespacing, scoped trend/flakes | tests: histories do not mix; sqlite round-trips identity; same key in two projects = two runs |
| **1.1.6** | console project switcher (cookie) and `ref` filter on runs/trend/flakes | tests: selector redirects and sets the cookie; project/ref reach the API; layout renders the switcher |
| **1.2.0** *(optional)* | per-project suite models loaded from the project's `branch`, branch dropdown from `/refs`, `extra_repos` allowlist for fork/PR heads | models cached by SHA; allowlisted URL runs, non-allowlisted rejected, fork run excluded from canonical trend |

The pre-release train applies: `v1.1.0-rc.N` per unit, plain `v1.1.0` at the
closer.

## Files

Expected: `store/store.go`, `workspace/{workspace,auth,refs,workspace_test}.go`,
`serve/{runner,server,projects,queue,trend,source,contract_test,workspace_runner_test}*.go`,
`cmd/gokata/{main,run}.go`, `config/config.go` (new registry loader or a small
`projcfg` file), `web/{app.go,templ/*,contract_test.go}`, new
`docs/deployment.md` section, `DESIGN.md` §6/§9/§10/§5.1 pipeline line, this
proposal.

## Risks

1. **Deploy keys are per repo.** Handled by the `auth` block: one key or token
   per project, injected into that project's git calls only. A machine user with
   access to every repository remains the simpler alternative when the client
   allows it. `workspace.gitOut` strips only `GOKATA_AUTH_*` today
   (`workspace.go:280-290`) and sets `GIT_TERMINAL_PROMPT=0`, so per-project git
   env is a change, not a flag.
2. **Concurrency is already 1.** `NewQueue(1)` (`serve/server.go:47`) makes every
   run process-wide serial. N repos queue behind each other. Decide: keep 1 for
   1.1.0, or add `--concurrency` plus a per-project cap so one busy repo cannot
   hold all slots.
3. **Disk.** Paths now multiply by repo and nothing prunes (`workspace/` has no
   prune). Document it; consider `gokata serve --prune` as a 1.1.x unit.
4. **Cache layout breaks existing volumes.** Documented wipe; no migration code.
5. **Arbitrary clone / SSRF** if a request ever supplies a URL:
   `Checkout` passes it straight into `git fetch <url>` (`workspace.go:95`).
   Registry and (optional) allowlist only; compare normalized values.
6. **Trend pollution** across refs and forks — decided in 1.1.1 by persisting
   `Ref`, scoped in 1.1.5.
7. **Console model** is one `suite.Model` plus one projection cache
   (`serve/cache.go`); per-project models need lazily loaded models for
   remote-only repos, not a clone of every repo at boot.

## Verification plan

- Every unit: `gofmt -l .`, `go build ./...`, `go vet ./...`,
  `GOKATA_MODE=scan go test -count=1 ./...`, `git diff --check`.
- New tests, in order of value:
  1. two repos under one workspace produce separate checkouts at the same SHA;
  2. a checkout's `gokata.yml` cannot add a project or change a repo URL;
  3. a zero-project and a one-project server serve identical `/v1` reads
     (`serve/contract_test.go` unmodified);
  4. a named ref re-fetches after the branch advances;
  5. `ref` values that start with `-`, contain `..`, or end in `.lock` are
     rejected before any git call;
  6. two projects with the same `idempotencyKey` create two runs;
  7. trend for project A excludes project B and excludes non-default refs.
- Manual smoke: two local repos, one `--projects` file, `POST /v1/runs` against
  each, branch run on `main`, cross-project list, `GET /v1/projects/{p}/refs`.
- No benchmark gates; the repo hash per checkout is off the hot path.

## Decisions

Closed before unit 1.1.1 landed. No external broker: the queue stays the
in-process Go semaphore in `serve/queue.go`, and concurrency is a local knob.
A Redis/SQS adapter stays deferred (DESIGN §11) until a deployment needs it.

1. Fork/PR allowlist (`extra_repos`) ships in 1.2.0, not 1.1.0.
2. Trend/flake default scope is canonical repo + default branch; `?ref=` widens.
3. Concurrency stays 1 for 1.1.0; `--concurrency` with a per-project cap is a
   later 1.1.x unit, still in-process and still Go channels.
4. Public field name is `project`.
5. Credentials are per-project references (`auth.ssh_key_file`, `auth.token_file`
   or `auth.token_env`), never inline in `repo` and never in the run record.
   Token auth goes through `GIT_ASKPASS`, not argv or the URL.

## Next

Review this proposal. On approval: land `v1.1.0-rc.1` as unit 1.1.1 (run
identity), then 1.1.2. Units 1.1.1 and 1.1.2 change no API surface, so they can
ship before the registry exists. The milestone handoff, the DESIGN amendment and
the deployment-doc corrections land with the units, not with this file.
