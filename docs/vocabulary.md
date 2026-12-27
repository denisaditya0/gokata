# Vocabulary

The words this repo uses for its own concepts, and the rules for adding more.
[DESIGN.md](DESIGN.md) §1.1 defines the *shapes* (kebab data, snake wire,
Pascal Go); this file fixes the *nouns* and the frozen names that must not
change.

**Status: v1.4.1.** Public API froze at `v1.0.0` (D13). A rename below that
touches an exported identifier is a v2 change, not a patch.

## Nouns

| Word | Means | Never means |
|---|---|---|
| **suite** | a test repository: scenarios + keywords + data + config | one execution |
| **scenario** | one `It`: an ordered list of steps plus labels | a Ginkgo spec (that is Ginkgo's word) |
| **step** | a data reference `{endpoint, service, condition}` | the keyword implementation |
| **keyword** | the Go `Execute*` implementation a step resolves to | a step |
| **endpoint** | the kebab-case name shared by step and keyword (`get-product`) | a URL |
| **condition** | one branch of an endpoint (`success`, `not-found`) | a run mode |
| **fixture** | the data block a scenario loads (`data:` key, label, or name) | the YAML file |
| **check** | the recorded assertion value (`checks.Check`) | the act of asserting |
| **assert** | the act that may fail; `validate.*` performs it | the record |
| **run** | one execution, stored and reported | the component that executes it |
| **runner** | the component that owns a run's lifecycle | a run |
| **project** | one registry entry: name + repo + ref + auth | a repository URL |
| **repo** | the git URL | the workspace directory |
| **mirror** | the bare clone under the workspace | a checkout |
| **checkout** | a worktree at one commit | the workspace |
| **workspace** | the root holding mirrors, checkouts and builds | one checkout |
| **artifact** | a file stored under a run (`events.jsonl`, `ginkgo.json`) | a report |
| **report** | a rendered view of a stored run | the run itself |
| **gate** | a quality policy evaluated over a stored run | a run status |
| **database** | a named connection pool with driver, DSN and pool settings | a database server |
| **service host** | an endpoint URL for a service with priority and timeout | a service instance |
| **kind** | a category of service (HTTP, database, etc.) | a service name |

Rules:

1. **run** is the noun for one execution; **runner** is the component. No
   "local run", no "run result" for anything but `report.RunResult`.
2. **fixture** is the noun; `data:` is the frozen wire key. `TD` is retired.
3. **check** is the record, **assert** is the act, **validator** is the
   function. "Expectation" is not a gokata word.
4. **scenario** is ours; **spec** is Ginkgo's. A rendered test case is a
   `report.Case`, never a `report.Spec`.
5. **endpoint** is a name, **URL** is a location. A step never holds a URL.

## Frozen wire names

These are part of a released contract. Renaming them is a version bump, not a
cleanup:

| Frozen | Where |
|---|---|
| `scenario:`, `steps:`, `before:`, `after:`, `defer:`, `data:`, `labels:`, `serial:`, `ordered:` | scenario YAML (§4.1) |
| `suiteVersion` | suite model JSON (§4.2) |
| `cancelled`, `timed_out`, `error`, `passed`, `failed` | run status, REST, reports |
| `gt`, `not-empty`, `jmespath`, `length`, `latency` | check/assertion kinds |
| `suite_start`, `suite_end`, `scenario_start`, `scenario_end`, `step`, `http`, `assertion`, `produces`, `requires` | NDJSON events |
| `GOKATA_EVENTS_FILE`, `GOKATA_EVENTS_OWNER`, `GOKATA_MODE`, `GOKATA_EMIT`, `GOKATA_DATA_*` | environment |
| `--binary`, `--repo`, `--projects`, `--run-timeout`, `--model-refresh`, `--retain-*` | CLI |
| `database:`, `http_transport:`, `service_hosts:`, `service_base_urls:` | configuration keys |

**`cancelled` is British on purpose** (it predates the freeze and appears in
stored history). Go's own sentinel is `context.Canceled`; when referring to
that, spell it the stdlib way.

## Spelling

American English for new prose: *normalize*, *serialize*, *behavior*,
*initialize*, *artifact*. Historical documents (`docs/handoffs/`,
`docs/release-notes/`, `CHANGELOG.md`) keep their original spelling — they are
records, not documentation.

## Library code

Packages under `suite/`, `astx/`, `checks/`, `state/`, `events/`, `registry/`
are imported by client suites:

- **No `fmt.Print*` and no `os.Exit`.** Return an error; the CLI prints it.
  `os.Exit` inside `SynchronizedBeforeSuite` phase 1 hangs every parallel
  worker until Ginkgo times out.
- **No emoji in errors or findings.** They are consumed by agents and CI logs.
- **`any` over `interface{}`** in new signatures (the repo is mid-migration;
  both compile).

## Parked for v2.0.0

Renames that read better but break the frozen API. Do them in one release with
a migration table, the way `v1.0.0` did:

| Now | v2 |
|---|---|
| `state.TD`, `TDString`, `TDInt`, `TDBool`, `HasTD` | `Fixture`, `FixtureString`, `FixtureInt`, `FixtureBool`, `HasFixture` |
| `checks.Assertion` | `checks.NewCheck` |
| `dsl.Hit(...).FromService(...).WithCondition(...)` | `dsl.Call(...).On(...).When(...)` |
| `serve.LocalRunner` | `serve.BinaryRunner` |
| `executor.Cmd` | `executor.Process` |
| `events.Owner` | `events.Boundaries` |
| `httpx.GetConfig`, `GetTimeout`, `GetScenarioLogs`, `ExecuteHTTPRequest` | `Config`, `Timeout`, `ScenarioLogs`, `Execute` |
| `store.GetArtifact` | `Artifact` |
| `suite.Capture` | `suite.ModelFrom` |
| `report.Spec` | `report.Case` |
| `workspace.SourceKey`, `DevBinary` | `SourceHash`, `WorkingTreeBinary` |
| `suite.Model.SuiteVersion`, `astx.Keyword.Declared`, `Scenario.Data` | `Version`, `DeclaredConditions`, `DataKey` |
| `openapi.File`, `openapi.Marshal` | `Scaffold`, `Render` |
| `trend.Trend`, `store.Store` | `trend.Buckets`, `store.Backend` |
