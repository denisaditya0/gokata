# AGENTS.md

Instructions for AI agents working in this repo. The design contract is
[DESIGN.md](DESIGN.md); the working agreement (handoff → review → commit) is
DESIGN.md §13.

## Code style

- Write **straight, simple code**: clear names, short functions, no cleverness.
- **Comments: less is more.** One short line only where the *why* is not
  obvious from the code itself.
- Long comments are for **genuinely technical content only**: a format spec, a
  concurrency or security note, a non-obvious invariant. Never narrate what
  the code does.
- Error messages say what failed and what to do about it.

## Language

- Plain English, direct sentences. Short beats clever.
- No enthusiasm comments, no marketing tone in code.

## Non-negotiables

1. **Neutral core.** No company vocabulary in framework code (`stage`, `ticket`,
   `PROJ-`). Clients declare it in `gokata.yml` (D9).
2. **The suite model is the single source of truth.** Views are functions of it;
   run data flows through the event stream. Nothing else.
3. **Ginkgo owns the scenario.** Everything finer (keywords, asserts) or coarser
   (run lifecycle) is ours. Never nest spec structure into Ginkgo.
4. **Handoff → review → commit.** No commit or tag without approval (DESIGN §13);
   ship `docs/handoffs/vX.Y.Z.md` with the change. Through `v0.4.0` there is a
   standing approval (DESIGN §13.6): ship each unit automatically, fix review
   findings before tagging, and hold one consolidated human review at the end
   of phase 4.

## Workflow

- **Handoff before code**: state the change, packages touched, files, risks,
  verification plan (DESIGN.md §13).
- **Review before commit**: nothing is committed or tagged until approved.
- Update DESIGN.md in the same change when behavior or format changes.
- Benchmarks live in-package as `testing.B`; CI runs them once as a smoke check
  and never asserts wall-clock timings.

## Repo map

| Path | Contents |
|---|---|
| `suite/` | scenario model, YAML parser, JSON schema, versioned emit |
| `dsl/` | `Hit().FromService().WithCondition()` keyword builder |
| `state/` | test context, fixture provider seam, mode flags |
| `checks/` | assertion seam (real vs dry checker) |
| `gate/` | quality policy over a stored run: pass rate, failures, flakes |
| `openapi/` | OpenAPI document → scenario scaffolds, unknown endpoints as findings |
| `lint/` | static K/E/W findings over model + keyword scan |
| `secrets/` | `${VAR}` interpolation from env / mounted files |
| `runner/`, `executor/` | run state machine and compiled-suite subprocess port |
| `workspace/` | git mirror/worktree per repository and per-SHA or working-tree build cache |
| `config/` | `gokata.yml` loader, client transport/TLS/proxy policy, label namespaces, run context |
| `httpx/` | HTTP client, base URL resolution, redaction; `httpx/request` pure request builder; `httpx/response` pure response value |
| `dbx/` | named SQL connections and `Execute`; `dbx/request` pure statement builder; `dbx/response` pure typed result |
| `validate/` | response assertions: Gomega via `checks` + strict JSON Schema |
| `events/` | NDJSON event stream |
| `serve/` | REST/SSE adapter, queue and supervisor, project registry and auth, workspace runner wiring |
| `store/` | run Store port, filesystem backend, plugin registry; SQLite lives in `store/sqlite` |
| `trend/` | pure run-history projections: pass-rate buckets, flake detection |
| `report/` | run-result renderers (json/junit/markdown/html) + client templates |
| `registry/` | service → keyword map |
| `astx/`, `graph/` | shipped in phases 1 / 2; graph owns journey/mindmap projections |
| `codegen/` | YAML → generated Ginkgo registrations (`gokata gen`) |
| `scenarios/` | authoring YAML (parsed by `gokata suite`) |
| `tests/` | Ginkgo suite, hooks, keyword implementations |
| `lsp/` | LSP wire + static keyword index (stdio) |
| `mcp/` | MCP tools: list_steps, validate, dry_run, trigger_run, get_report, get_flakes |
| `cmd/gokata/` | CLI (`version`, `suite`, `astx`, `lint`, `gen`, `run`, `report`, `serve`, `demo`, `prune`) |
| `web/`, `cmd/gokata-web/` | standalone TestOps-style console over REST: shadcn-templ components (`web/components/`, `web/utils/`), Tailwind v4 CSS (`web/assets/css/` → `web/static/app.css`), coverage-gap journey canvas, live SSE timeline, project switcher, `/healthz` |
| `deploy/`, `scripts/`, `testdata/container-suite/`, `testdata/complex-suite/` | hardened compose stack with healthchecks, `scripts/pagesdemo` console snapshot generator, container smoke fixture and complex journey demo suite |
| `cmd/gokata-ls/` | LSP binary: completion + go-to-keyword |
| `cmd/gokata-mcp/` | MCP binary: agent authoring tools |

Release train: tags are made by hand. Each shipped unit gets a small
pre-release (`v0.2.0-rc.1`, `-rc.2`, …); the phase closer is a plain tag
(`v0.2.0`) with the detailed notes. Merges stay untagged; PRs are used for
later phases.
