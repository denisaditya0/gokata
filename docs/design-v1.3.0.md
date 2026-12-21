# Design proposal — run operations (v1.3.0)

> **Status: in progress — 1.3.1 (scheduled retention and prune) implemented.**
> Not a milestone handoff; the `v1.3.0` handoff is written at the tag per
> `docs/handoffs/README.md`. Review artifact per DESIGN §13.

## Problem

The runner now supervises execution, but the data it leaves behind is still
manual: `Store.Retain` had no caller outside tests, and the workspace cache has
no cleanup path at all. `docs/deployment.md` told operators to prune by hand.

## Units

| Patch | Delivers | Gate |
|---|---|---|
| **1.3.1** | `serve --retain-runs/--retain-age/--retain-interval` applied at boot and on a ticker; `gokata prune --workspace --older-than --dry-run` for checkouts and build dirs, mirror kept | tests: retention removes old runs and keeps recent ones; prune removes only stale leaves, dry run changes nothing |
| **1.3.2** | `gokata gate` / `run --gate`: pass-rate, flake and coverage policy with a distinct exit code | tests: each policy passes/fails; gate failure is not a test failure |
| **1.3.3** | Per-project suite models loaded from `branch` and cached by SHA; console notice removed; `/refs` dropdown | tests: two projects render their own model; a branch advance reloads |
| **1.3.4** | `gokata import openapi`: scaffold scenarios per operation, report endpoints missing from the keyword registry | tests: a spec produces scenarios and findings; output lints clean |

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

## Risks

- A too-aggressive `--retain-runs` deletes flake history; the flag is opt-in and
  logged per run removed.
- Pruning during a run can remove a checkout the suite is using; the age
  guidance and the cron advice are the guard, not a lock.
- Gates depend on stored artifacts; a missing report is a gate error, not a
  pass.
