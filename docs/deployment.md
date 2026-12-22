# Deployment

Two images are built from the same Dockerfile:

| Target | Contains | Listens |
|---|---|---|
| `gokata` (default) | `gokata` binary, Go toolchain, git, SSH client | `8080` (REST) |
| `web` | `gokata-web` binary, CA certificates only | `8081` (HTML) |

Both binaries expose an unauthenticated `GET /healthz` liveness endpoint
returning `200 ok`, and compose wires it into healthchecks. `web` waits for a
healthy API before starting. Both services drop all Linux capabilities, set
`no-new-privileges`, and run an init process so the runner's suite
subprocesses are reaped cleanly.

## Mounted client suite

Point `SUITE_DIR` at an existing client checkout. The runner reads scenarios and
steps from that checkout at startup, then builds each suite binary from a git
SHA inside its own workspace cache.

```bash
export SUITE_DIR=/abs/path/to/client-suite
docker compose -f deploy/compose.yml up -d --build --wait
curl http://127.0.0.1:8080/v1/suite
# web console: http://127.0.0.1:8081/
```

The suite checkout is mounted writable: client `gokata.yml` files commonly point
sqlite at `reports/demo.db`, and YAML-authoritative suites write back to
`scenarios/` (Go-authoritative suites have no `scenarios/` and reject write-back).
The mirror, worktrees and binary cache live in the named volume under
`/var/lib/gokata`. If you need a read-only checkout, configure the client store
with an absolute `/var/lib/gokata/reports` path first. Scenario write-back from
the web console works with the default writable mount. On native Linux Docker,
the container runs as UID `10001`; make sure the mounted checkout is writable by
that UID (or chown it) so a client sqlite DSN under `reports/` can be opened.

The runner image marks `/suite` as a git `safe.directory`, so a host bind mount
owned by another UID works without changing ownership. If you move the checkout
to another path, set `safe.directory` for that path instead.

Trigger a run with a commit SHA reachable from a branch in the mounted repo:

```bash
curl -X POST http://127.0.0.1:8080/v1/runs \
  -H 'Content-Type: application/json' \
  -d '{"ref":"<branch|tag|commit>","mode":"scan"}'
```

The first run fetches the commit and compiles the suite; later runs reuse the
cache. No pre-built `--binary` is needed.

## Remote repository

To let the runner clone by itself, override the command with a remote URL or an
scp-style SSH URL:

```yaml
services:
  gokata:
    command:
      - serve
      - --addr
      - :8080
      - --repo
      - git@github.com:org/client-suite.git
      - --workspace
      - /var/lib/gokata/workspace
      - --store
      - /var/lib/gokata/reports
```

The suite model is loaded once at startup from local files if present: YAML
from `--scenarios`, or Go registrations from `tests/scenarios` for
`authoring.source: go`. It is never loaded from a run's commit/ref, so a
remote-only repository (no local files) shows empty scenario and journey pages
while runs still execute checkout code.

Mount a passphrase-less deploy key at `/var/lib/gokata/.ssh/id_ed25519` and a
pre-populated `known_hosts` beside it (or forward an SSH agent socket). Never
put credentials in the URL. One workspace root can serve several repositories:
each gets its own mirror, checkout tree and build cache, keyed by a hash of the
normalized URL. Do not share a root between server processes. A root created
before v1.1.0 used flat `<sha>` paths; point `--workspace` at a fresh directory
and let it refetch. Checkouts and binaries grow without bound; prune them while
the server is idle.

## Several repositories

One server can run against many repositories: mount a registry and point `serve`
at it.

```yaml
# projects.yml - server-side, strict: an unknown key fails at boot
projects:
  core:
    repo: git@github.com:org/suite-core.git
    suite_pkg: ./tests/scenarios
    auth:
      ssh_key_file: /run/secrets/core_deploy_key
  billing:
    repo: https://git.example.com/org/suite-billing.git
    branch: main
    suite_pkg: ./services/billing/tests
    auth:
      token_file: /run/secrets/billing_token
```

```yaml
services:
  gokata:
    command:
      - serve
      - --addr
      - :8080
      - --projects
      - /run/gokata/projects.yml
      - --workspace
      - /var/lib/gokata/workspace
      - --store
      - /var/lib/gokata/reports
```

Each project needs its own credential: deploy keys and fine-grained tokens are
scoped to one repository.

- `branch` is the default ref for runs that omit `ref`; any branch, tag or
  commit can be passed per run. `GET /v1/projects/{p}/refs?refresh=1` lists
  branches and tags from the mirror.
- One store holds every project's runs. Filter reads with `?project=` and
  `?ref=`; trend and flakes default to a project's `branch` unless `?ref=` is
  given. Retention (`plugins.store`, `gokata report`) stays global, so export
  per project with the filters if you need to hand history to a client.
- The console's project switcher sets `?project=<name>` once and keeps it in a
  cookie, so its pages, pagination and filters stay scoped without rewriting
  every link. The `ref` field on runs/trend/flakes accepts a branch, tag or
  commit.
- `auth.ssh_key_file` adds that key to the project's git calls only.
- `auth.token_file` (or `token_env`) answers git's credential prompt through
  `GIT_ASKPASS`, so the token never reaches the URL, the process arguments or
  the run record. `username` defaults to `x-access-token`.
- Secret paths may be relative to the registry file. A missing file or an unset
  `token_env` fails at boot, not on the first run.
- Rotate by replacing the mounted secret: the token is read on each fetch and
  the key on each ssh call, so no restart is needed.
- Git credentials are stripped from the suite subprocess and the checkout build,
  so client test code cannot read them.
- A project's `repo` is its identity. Changing it means a new project name;
  history does not follow.
- `branch` also supplies the suite model the console shows: `?project=<name>`
  loads it from that branch's checkout, cached by commit, so a branch advance
  reloads. Without `branch`, suite pages for that project return an error rather
  than an empty model.
- Suite models are reused for `--model-refresh` (1m default; `0` checks git on
  every request), bounded to 256 files / 16 MiB before parsing, and read only
  `authoring.source` from the checkout's config — a model page never validates
  or loads the client's TLS files.
- Scenario write-back (`POST /v1/scenarios`) remains server-local: with
  `--projects`, author scenarios in the repository and let the next model load
  pick them up.
- `--repo` still works for one repository (implicit project `default`) and keeps
  using the ambient key or agent. `--dev` remains single-repository.

## Retention and pruning

Serve retention keeps the store bounded:
`serve --retain-runs 200 --retain-age 720h` (both `0` by default, no limit) runs
at startup and every `--retain-interval` (1h). Removed runs take their artifacts
with them.

Workspace checkouts and builds are pruned separately, while the server is idle:

```bash
gokata prune --workspace /var/lib/gokata/workspace --older-than 168h --dry-run
gokata prune --workspace /var/lib/gokata/workspace --older-than 168h
```

It removes `checkouts/<repo>/<sha>` and `bin/<repo>/<sha>/<hash>` entries older
than the age and keeps every mirror; a pruned checkout is refetched and rebuilt
on the next run. Reuse bumps the entry's mtime (checkout reuse and a build-cache
hit), so an entry a live run just read never looks old. Still run prune from a
cron with a generous age: a run can start between the scan and the delete.

## Gates

`gokata gate` applies a quality policy to a stored run and exits `3` when it
fails, so CI can tell a policy violation from a broken suite (`1`):

```bash
gokata run --binary ./suite.test --store /var/lib/gokata/reports
gokata gate --store /var/lib/gokata/reports \
  --min-pass-rate 0.95 --max-failures 0 --max-flakes 0
```

Checks are opt-in: `--min-pass-rate` (spec-level), `--max-failures N`,
`--max-flakes N`, and `--require-pass` (on by default; disable with
`--require-pass=false`). `--json` prints the verdict for machines. Coverage is
not part of a run report; gate it from the suite model instead.

The `--binary` path stays available for pre-built suites:

```bash
docker run --rm -p 127.0.0.1:8080:8080 -v /abs/suite:/suite:rw -v gokata-data:/var/lib/gokata gokata:local \
  serve --addr :8080 --binary /suite/suite.test --scenarios /suite/scenarios --store /var/lib/gokata/reports
```

## Events and fixtures

By default the runner writes `suite_start`/`suite_end`, merges worker event
files, and loads fixtures lazily from the checkout. In workspace mode the
checked-out `gokata.yml` overrides server-side `events.owner` and `data.source`.
Older suites can set `events.owner: hooks` and `data.source: hooks` to keep
client hooks in charge. Pass a fixture environment with `--data-env` on the
runner or via the `run_context` label on `POST /v1/runs`.

`--concurrency` sets how many runs execute at once across all projects
(`max_concurrency` caps one project). With `--projects`, `POST /v1/runs` returns
as soon as the run is queued: poll `GET /v1/runs/{id}` or follow
`/v1/runs/{id}/events`. `--repo` and `--binary` keep the synchronous trigger.
`GET /v1/queue` shows slots, running and waiting runs; `GET /readyz` answers 503
while the server drains.

`--max-procs` caps `procs` on `POST /v1/runs` (default: the host's CPU count).
A run with `procs > 1` executes the suite's **own** Ginkgo CLI on that checkout
(built from the suite module and cached by SHA, so the parallel protocol matches
the suite's ginkgo version). Each worker writes its own event stream and the
runner merges them under `events.jsonl`; the CLI writes one aggregated
`ginkgo.json`. `--binary` runs stay serial because the suite's module is
unknown; `procs` is capped, never silently ignored.

`GET /metrics` renders Prometheus text (outside auth, like the probes):
`gokata_up`, `gokata_runs{project,status}` and, with the supervisor,
`gokata_queue_slots`, `gokata_queue_running`, `gokata_queue_waiting`.
`gokata_runs` is a gauge: retention can lower it.

On SIGTERM the server stops accepting work, cancels live runs, and shuts down.
A hard kill leaves runs `running`/`queued`; the next start marks them `error`
with `interrupted.txt`, so the console never shows a phantom run.

## Deadlines and termination

`serve --run-timeout 30m` bounds a run after validation; `0` disables it. A
project may set `timeout:` in `projects.yml`, and a request may send
`"timeout": "20m"` up to `--max-run-timeout` (6h default, `0` disables the cap).
`gokata run` accepts `--run-timeout` too, defaulting to no deadline.

When the deadline fires the run becomes `timed_out`. Its artifacts are kept
(`events.jsonl`, any partial `ginkgo.json`) plus `timeout.txt`; a partial report
never turns a timed-out run into `passed`. `POST /v1/runs/{id}/cancel` stops a
run as `cancelled` instead.

A suite that dies before writing a report stores `stderr.txt` (the last 64 KiB)
so a compile failure or a panic is still diagnosable. Captured stdout/stderr are
always capped at a 64 KiB tail, so a noisy suite cannot grow server memory.

Stopping a suite sends SIGTERM to its process group on Unix, waits
`--kill-grace` (10s default), then SIGKILLs. On Windows the tree is ended with
`taskkill /T /F`. Size `--run-timeout` above your slowest legitimate suite: the
same clock covers a hung fetch or build.

A live run's deadline can be raised or replaced:
`POST /v1/runs/{id}/deadline {"extend":"10m"}` (or `{"timeout":"45m"}`), bounded
by `--max-run-timeout`. Every run writes `timings.json` and exposes it at
`GET /v1/runs/{id}/timings`: provisioning with fetch/worktree split, building
with a cache-hit flag, running split into suite setup, specs and teardown,
collecting split into events/report/artifacts, and the five slowest specs. Check
it first when a run "took too long" before reading logs.

## Auth and TLS

Basic auth is optional. Set both `GOKATA_AUTH_USER` and `GOKATA_AUTH_PASSWORD`
in the API environment; `GOKATA_AUTH_PASSWORD_FILE` is forwarded by compose too
and must point to a file mounted into the API container. A half-configured setup
is an error. The web console forwards the browser's `Authorization` header and
never stores credentials. Ports bind to loopback by default. For remote access,
put a TLS-terminating reverse proxy in front of both services.

## Verify

```bash
docker build --target gokata -t gokata:local .
docker build --target web -t gokata-web:local .
docker compose -f deploy/compose.yml config
bash scripts/smoke-container.sh
```

The smoke script builds a temporary git fixture, submits a run by SHA with no
pre-built binary, waits for `passed`, and checks the report and web pages.
Images are not published to a registry; build them locally or in CI.
