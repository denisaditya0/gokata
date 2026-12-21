# Design proposal — run supervision (v1.2.0)

> **Status: in progress — 1.2.1 (deadlines and termination), 1.2.2 (live
> deadline, phase timings), 1.2.3 (supervisor, async trigger, drain), 1.2.4
> (metrics) and 1.2.5 (console honesty) implemented. Stale-slot heartbeats were
> dropped: a separate heartbeat goroutine cannot detect a hung suite, and the
> deadline already terminates it.**
> Not a milestone handoff; the `v1.2.0` handoff is written at the tag per
> `docs/handoffs/README.md`. Review artifact per DESIGN §13.

## Problem

The runner declares outcomes it cannot reach and stops processes it cannot
fully control:

- `timed_out` exists in `runner/state.go` with a `running → timed_out` edge and
  no code that produces it. A hung suite holds the only queue slot
  (`serve.NewQueue(1)`) and the triggering HTTP request, which is synchronous.
- Cancellation is `exec.CommandContext` default: SIGKILL to the direct child
  only. A suite that spawns helpers leaves them running.
- A restart leaves non-terminal runs persisted forever; no phase timings are
  kept, so "why did this take 12 minutes" cannot be answered after the fact.
- `executor.req.Timeout` is supported and tested, but the runner never sets it.

## Units

| Patch | Delivers | Gate |
|---|---|---|
| **1.2.1** | Run deadline (server/project/request), `timed_out` from provision/build/run, SIGTERM→grace→SIGKILL process group, `timeout.txt` | tests: a sleeping suite times out, a cancelled suite is not `timed_out`, a partial report cannot mark it passed |
| **1.2.2** | `POST /v1/runs/{id}/deadline` (set/extend a live deadline), `timings.json` with fetch/worktree split, cache-hit flag, setup/execute/teardown and slowest specs, `GET /v1/runs/{id}/timings` | tests: extend keeps a run alive past its original limit; stage split derives from a report; large output survives a clean exit |
| **1.2.3** | Supervisor: slot ownership, per-project `max_concurrency`, async `POST /v1/runs`, panic recovery per slot, boot reconciliation, SIGTERM drain, `GET /v1/queue`, `/readyz` | tests: a trigger returns while the run is queued; project caps hold; a panic frees its slot; interrupted runs become `error` at boot |
| **1.2.4** | `GET /metrics` (up, runs by project/status, queue gauges) | exposition format test; probe routes stay additive |
| **1.2.5** | Console honesty: journey/scenarios say they render the server-local model when projects are configured | test: both pages carry the notice with two projects |

Not in this phase: process-isolated workers, a shared/remote queue, container
per run, per-request deadlines beyond the cap.

## Decisions taken

1. Deadline covers `provisioning`, `building` and `running`; it starts after
   `validating`, so queue wait is never charged.
2. Default `30m` on `serve`, `6h` cap for request values, `10s` kill grace,
   `0` disables the deadline. `gokata run` defaults to no deadline.
3. A fired deadline is `timed_out` even if the suite already wrote a report; a
   partial report must not produce `passed`.
4. Killing is process-group based on Unix; Windows uses `taskkill /T /F`.
5. The supervisor stays in-process; workers become subprocesses only if scale
   asks for it, behind the same `Runner` port.

## Risks

- A too-short default turns legitimately long suites red; every layer can
  override, and `timeout.txt` names the limit.
- Process-group kill is best-effort on Windows; grandchildren are ended by
  `taskkill`, and if it fails the direct child is still killed.
- `timed_out` is terminal, so a client must re-trigger with a longer `timeout`;
  extend-in-place arrives in 1.2.2.
