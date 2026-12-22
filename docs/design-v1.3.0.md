# Design proposal — run operations (v1.3.0)

> **Status: delivered in `v1.3.0`** (units 1.3.1-1.3.5, see
> `docs/handoffs/v1.3.0.md`). Not a milestone handoff; the tag-time handoff is
> in `docs/handoffs/`. This document is the proposal record per DESIGN §13.

## Problem

The runner now supervises execution, but the data it leaves behind is still
manual: `Store.Retain` had no caller outside tests, and the workspace cache has
no cleanup path at all. `docs/deployment.md` told operators to prune by hand.

## Units

| Patch | Delivers | Gate |
|---|---|---|
| **1.3.1** | `serve --retain-runs/--retain-age/--retain-interval` applied at boot and on a ticker; `gokata prune --workspace --older-than --dry-run` for checkouts and build dirs, mirror kept | tests: retention removes old runs and keeps recent ones; prune removes only stale leaves, dry run changes nothing |
| **1.3.2** | `gokata gate` / `run --gate`: pass-rate, flake and coverage policy with a distinct exit code | tests: each policy passes/fails; gate failure is not a test failure |

> 1.3.2 shipped pass rate, failure and flake checks over the stored report. A
> coverage gate needs the suite model, so it moved to the lint side rather than
> pretending a run report carries coverage.
| **1.3.3** | Per-project suite models loaded from `branch` and cached by SHA; console notice removed; `/refs` dropdown | tests: two projects render their own model; a branch advance reloads |
| **1.3.4** | `gokata import openapi`: scaffold scenarios per operation, report endpoints missing from the keyword registry | tests: a spec produces scenarios and findings; generated YAML parses and lints |

## Decisions taken

1. **Retention is off by default** (`0`), because deleting run history is a
   policy decision. It runs at boot and every interval, so a restart does not
   leave a backlog.
2. **Prune keeps the mirror.** Refetching is the expensive part; checkouts and
   builds are reproducible.
3. **Prune is idle-only.** A reused checkout keeps its original mtime, so the
   command documents "while idle" rather than pretending it can see live runs.
4. **Gates exit 3**, so CI distinguishes "tests failed" (1) from "policy
   failed".
5. **OpenAPI import scaffolds scenarios only**, never Go keywords; unknown
   endpoints become findings rather than silent gaps.

## Review (audit of 1.2-1.3 before the closer)

**Fixed in this phase.**

1. The idempotency table kept one entry per key for the life of the process.
   It now sweeps entries older than 24h once past 1024 keys; a retry refreshes
   its entry. Tested with an aged table.
2. `Supervisor.Close` cancelled live runs but dropped queued ones, leaving them
   `queued` until the next boot. Both are cancelled now, and a test drains a
   live run plus a waiting run.
3. `gokata_runs_total` was a counter computed from a store that retention
   shrinks, so it could decrease. Renamed to the gauge `gokata_runs`.
4. `TestClientRetryRespectsContext` needed one attempt inside a 20ms deadline
   and flaked under parallel load. The handler now cancels after the first hit;
   no wall-clock race.
5. Coverage closed: retention on the interval path, `/readyz` answering 503
   while draining, the queue sweep, and draining queued runs.

**Deferred, with reasons.**

- A failed suite's stderr is not persisted when no report exists; `stderr.txt`
  would help diagnosis but needs executor-result plumbing. *(Fixed in 1.4.3:
  the executor keeps a bounded tail and the runner stores it as `stderr.txt`.)*
- `/v1/runs` and `/metrics` still scan the whole store per call. Push filters
  or cached counters into the Store port when run counts outgrow retention.
  *(Fixed in 1.4.1: optional `PagedStore`/`CounterStore`.)*
- Prune can race a live run using an old checkout; the age guidance and
  idle-only cron are the guard. Bumping mtime on checkout reuse would make it
  safe under load. *(Fixed in 1.4.3: checkout and build-cache reuse bump the
  mtime; an idle cron is still the documented posture.)*
- `maxPending` is a fixed 256 with no per-project share; one flooding project
  can fill it. Fair queueing belongs with remote workers.
- `report.Normalize` formats durations as strings while `timings` re-parses the
  raw report. Unify if a second consumer appears.
- Windows tree termination is best-effort for grandchildren (`taskkill` bounded
  to one second).
- `/metrics` is unauthenticated by design (loopback assumption); add a separate
  bind if remote scraping is ever needed.

## Post-1.3 audit (pre-1.4)

**Fixed.** A project model read no longer runs full config validation: only
`authoring.source` is read (bounded to 1 MiB), so a checkout's TLS file paths
can neither fail the page nor be read from the console. Suite source directories
are bounded (256 files / 16 MiB) before parsing. A loaded model is reused for
`--model-refresh` (default 1m), so console pages stop fetching the remote on
every request; `0` restores per-request checks. The supervisor registers its
WaitGroup entry under the lock, removing an `Add`/`Wait` race at shutdown, and
`/v1/queue` live entries are sorted. OpenAPI import rejects stray arguments and
specs over 16 MiB.

**Known and deferred.** `/v1/runs` and `/metrics` still scan the whole store per
call; push filters/counters into the Store port when counts outgrow retention
(fixed in 1.4.1). Prune could race a live run using an old checkout; reuse now
bumps the mtime and the executor keeps a bounded tail, so `stderr.txt` lands
with a failed report-less run (fixed in 1.4.3). `maxPending` remains a flat 256
with no per-project share.
`POST /v1/scenarios` writes server-local files even with projects configured.
Windows tree termination is best-effort for grandchildren. `/metrics` stays
unauthenticated by design (loopback assumption).

## Risks

- A too-aggressive `--retain-runs` deletes flake history; the flag is opt-in and
  logged per run removed.
- Pruning during a run can remove a checkout the suite is using; the age
  guidance and the cron advice are the guard, not a lock.
- Gates depend on stored artifacts; a missing report is a gate error, not a
  pass.
