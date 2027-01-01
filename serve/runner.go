package serve

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/executor"
	"github.com/denisaditya0/gokata/report"
	"github.com/denisaditya0/gokata/runner"
	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/suite"
	"github.com/denisaditya0/gokata/workspace"
)

// ginkgoCLIPkg is built from the suite's own module so the parallel protocol
// matches the suite's ginkgo version.
const ginkgoCLIPkg = "github.com/onsi/ginkgo/v2/ginkgo"

// RunRequest is the POST /runs body.
type RunRequest struct {
	Project        string              `json:"project,omitempty"`
	Ref            string              `json:"ref"`
	Timeout        string              `json:"timeout,omitempty"`
	Mode           string              `json:"mode"`
	Filter         string              `json:"filter"`
	Labels         map[string][]string `json:"labels,omitempty"`
	Emits          []string            `json:"emits,omitempty"`
	Procs          int                 `json:"procs,omitempty"`
	Seed           int64               `json:"seed,omitempty"`
	FlakeAttempts  int                 `json:"flakeAttempts,omitempty"`
	IdempotencyKey string              `json:"idempotencyKey,omitempty"`
}

// Runner starts and cancels a run. The REST layer stays stateless.
type Runner interface {
	Start(ctx context.Context, run store.Run, req RunRequest) error
	Cancel(ctx context.Context, id string) error
}

// RequestValidator lets a runner reject requests before a run is allocated.
type RequestValidator interface {
	ValidateRequest(RunRequest) error
}

// errRunTimeout is the cancel cause when a run exceeds its deadline.
var errRunTimeout = errors.New("serve: run deadline exceeded")

// LocalRunner executes a compiled suite binary through the Executor port.
type LocalRunner struct {
	Binary string
	Store  store.Store

	// Workspace mode: clone by ref, build the suite binary, run in the checkout.
	Workspace *workspace.Workspace
	RepoURL   string
	SuitePkg  string
	// Project names the run's history bucket; empty means the server runs one
	// unnamed project.
	Project string
	// Auth is how git reaches RepoURL; the zero value uses ambient auth.
	Auth workspace.Auth

	// Event and fixture ownership. Empty means runner-owned events and auto
	// fixture loading; "hooks" preserves the older client-hook behavior.
	EventsOwner string
	DataSource  string
	DataEnv     string
	RunContext  string
	// Dir is the working directory for a pre-built binary (MCP --root).
	Dir string
	// Dev keys the build cache by working-tree content so uncommitted edits
	// rebuild; production stays pinned to the commit SHA.
	Dev bool

	// DefaultRef runs when a request omits ref; empty keeps ref required.
	DefaultRef string
	// LocalModel is the server-local suite model, served in the implicit
	// repository mode where there is no branch to check out.
	LocalModel suite.Model
	// ModelRefresh reuses a loaded project model for this long before touching
	// git again; zero re-checks on every request.
	ModelRefresh time.Duration
	// RunTimeout bounds a run after validation; zero disables the deadline.
	RunTimeout time.Duration
	// MaxRunTimeout caps a request-supplied timeout; zero means no cap.
	MaxRunTimeout time.Duration
	// KillGrace is how long a stopped suite may take to exit before it is
	// killed. Zero kills immediately.
	KillGrace time.Duration
	// MaxProcs caps a request's procs; zero means runtime.NumCPU(). Parallel
	// runs need a repository checkout and go through the Ginkgo CLI.
	MaxProcs int

	mu     sync.Mutex
	cancel map[string]context.CancelFunc
	clocks map[string]*runClock

	modelMu   sync.Mutex
	modelSHA  string
	modelData suite.Model
	modelAt   time.Time
}

// runOptions is resolved per run: checkout config overrides server flags in
// workspace mode, so a client can opt into hooks-owned events or fixtures.
type runOptions struct {
	eventsOwner string
	dataSource  string
	dataEnv     string
	runContext  string
	// stageValues are the run_context namespace's enum values, used to detect
	// a filter that selects a stage other than dataEnv.
	stageValues []string
}

// runPlan is how a suite is executed. procs == 1 runs the suite binary
// directly (serial); procs > 1 runs the suite-pinned Ginkgo CLI, which owns the
// process protocol.
type runPlan struct {
	procs  int
	ginkgo string
}

// procsFor resolves and caps the requested parallelism.
func (r *LocalRunner) procsFor(requested int) (int, error) {
	if requested < 0 {
		return 0, fmt.Errorf("serve: procs must be non-negative")
	}
	if requested <= 1 {
		return 1, nil
	}
	if r.Workspace == nil {
		return 0, fmt.Errorf("serve: procs > 1 needs a repository checkout; --binary runs are serial")
	}
	limit := r.MaxProcs
	if limit <= 0 {
		limit = runtime.NumCPU()
	}
	if requested > limit {
		requested = limit
	}
	if requested < 1 {
		requested = 1
	}
	return requested, nil
}

// ginkgoCLIArgs renders the CLI invocation for a precompiled suite. The suite
// path must be relative to the CLI's working directory (an absolute drive path
// panics Ginkgo's relPath on Windows).
func ginkgoCLIArgs(procs int, reportPath, filter string, seed int64, flakeAttempts int, suite string) []string {
	args := []string{fmt.Sprintf("--procs=%d", procs), "--json-report=" + reportPath}
	if filter != "" {
		args = append(args, "--label-filter="+filter)
	}
	if seed > 0 {
		args = append(args, fmt.Sprintf("--seed=%d", seed))
	}
	if flakeAttempts > 0 {
		args = append(args, fmt.Sprintf("--flake-attempts=%d", flakeAttempts))
	}
	return append(args, suite)
}

// execArgs picks the direct binary or the Ginkgo CLI invocation.
func (r *LocalRunner) execArgs(plan runPlan, req RunRequest, run store.Run, reportPath, binary, dir string) ([]string, string, error) {
	seed := req.Seed
	if seed == 0 {
		seed = run.Seed
	}
	if plan.procs > 1 {
		if plan.ginkgo == "" {
			return nil, "", fmt.Errorf("serve: parallel run has no ginkgo CLI")
		}
		suitePath, err := filepath.Rel(dir, binary)
		if err != nil {
			return nil, "", fmt.Errorf("serve: parallel suite path: %w", err)
		}
		if filepath.IsAbs(suitePath) {
			return nil, "", fmt.Errorf("serve: parallel suite path %q is absolute", suitePath)
		}
		return ginkgoCLIArgs(plan.procs, reportPath, req.Filter, seed, req.FlakeAttempts, suitePath), plan.ginkgo, nil
	}
	args := []string{"--ginkgo.json-report=" + reportPath}
	if req.Filter != "" {
		args = append(args, "--ginkgo.label-filter="+req.Filter)
	}
	if seed > 0 {
		args = append(args, fmt.Sprintf("--ginkgo.seed=%d", seed))
	}
	if req.FlakeAttempts > 0 {
		args = append(args, fmt.Sprintf("--ginkgo.flake-attempts=%d", req.FlakeAttempts))
	}
	return args, binary, nil
}

func (o *runOptions) applyConfig(cfg *config.Config) {
	if cfg.Events.Owner != "" {
		o.eventsOwner = cfg.Events.Owner
	}
	if cfg.Data.Source != "" {
		o.dataSource = cfg.Data.Source
	}
	if cfg.RunContext != "" {
		o.runContext = cfg.RunContext
		if rule, ok := cfg.Labels[cfg.RunContext]; ok {
			o.stageValues = rule.Enum
		}
	}
}

// ValidateRequest requires a valid ref, or a configured default branch.
func (r *LocalRunner) ValidateRequest(req RunRequest) error {
	if r.Workspace != nil && req.Ref == "" && r.DefaultRef == "" {
		return fmt.Errorf("ref is required with the workspace runner")
	}
	if err := validateRef(req.Ref); err != nil {
		return err
	}
	if req.Procs > 1 && r.Workspace == nil {
		return fmt.Errorf("procs > 1 needs a repository checkout; --binary runs are serial")
	}
	return r.validateTimeout(req.Timeout)
}

func (r *LocalRunner) validateTimeout(value string) error {
	if value == "" {
		return nil
	}
	limit, err := time.ParseDuration(value)
	if err != nil || limit <= 0 {
		return fmt.Errorf("timeout must be a positive duration such as 30m")
	}
	if r.MaxRunTimeout > 0 && limit > r.MaxRunTimeout {
		return fmt.Errorf("timeout %s exceeds the server maximum %s", limit, r.MaxRunTimeout)
	}
	return nil
}

// runLimit resolves the deadline: the request value, then the project/server
// default. Zero means no deadline.
func (r *LocalRunner) runLimit(req RunRequest) time.Duration {
	if req.Timeout != "" {
		if limit, err := time.ParseDuration(req.Timeout); err == nil && limit > 0 {
			return limit
		}
	}
	return r.RunTimeout
}

func (r *LocalRunner) Start(ctx context.Context, run store.Run, req RunRequest) error {
	if r.Binary == "" && r.Workspace == nil {
		return fmt.Errorf("serve: no suite binary configured")
	}
	procs, err := r.procsFor(req.Procs)
	if err != nil {
		return err
	}
	plan := runPlan{procs: procs}
	if req.Seed > 0 {
		run.Seed = req.Seed
	}
	// Register cancellation before any fetch/build work so a client can stop it.
	runCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	r.mu.Lock()
	if r.cancel == nil {
		r.cancel = map[string]context.CancelFunc{}
	}
	r.cancel[run.ID] = func() { cancel(context.Canceled) }
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.cancel, run.ID)
		r.mu.Unlock()
	}()

	storeCtx := context.WithoutCancel(runCtx)
	machine := runner.New()
	tel := workspace.NewTelemetry()
	runCtx = workspace.WithTelemetry(runCtx, tel)
	opts := runOptions{
		eventsOwner: r.EventsOwner, dataSource: r.DataSource,
		dataEnv: r.DataEnv, runContext: r.RunContext,
	}
	// Identity is recorded before any step can fail; Ref stays the request and
	// SHA becomes the resolved commit.
	if run.Project == "" {
		run.Project = r.Project
	}
	if run.Ref == "" {
		run.Ref = req.Ref
	}
	if run.Ref == "" {
		run.Ref = r.DefaultRef
	}
	if run.Repo == "" && r.Workspace != nil {
		run.Repo = workspace.NormalizeRepo(r.RepoURL)
	}
	// Record the label filter that selected specs so trend and gate can tell a
	// smoke run from a full-suite run.
	run.Filter = req.Filter
	binary, dir := r.Binary, r.Dir
	var templates report.Templates
	timings := newRunTimings()
	if err := r.advance(storeCtx, &run, machine, runner.Validating); err != nil {
		return r.fail(storeCtx, runCtx, run, machine, err)
	}
	timings.mark("validating")
	// The deadline starts after validation: queue wait and local validation are
	// never charged to the suite.
	if limit := r.runLimit(req); limit > 0 {
		clock := newRunClock(cancel, limit, r.MaxRunTimeout)
		r.mu.Lock()
		if r.clocks == nil {
			r.clocks = map[string]*runClock{}
		}
		r.clocks[run.ID] = clock
		r.mu.Unlock()
		defer func() {
			r.mu.Lock()
			delete(r.clocks, run.ID)
			r.mu.Unlock()
			clock.stop()
		}()
	}
	if r.Workspace != nil {
		// Workspace runs always scope report templates to the checkout, even
		// when it declares none, so server-startup templates cannot leak in.
		templates = report.Templates{}
		if err := r.advance(storeCtx, &run, machine, runner.Provisioning); err != nil {
			return r.fail(storeCtx, runCtx, run, machine, err)
		}
		checkout, sha, err := r.Workspace.Checkout(runCtx, r.RepoURL, run.Ref, r.Auth)
		if err != nil {
			return r.fail(storeCtx, runCtx, run, machine, err)
		}
		timings.mark("provisioning")
		pkg := r.SuitePkg
		if pkg == "" {
			pkg = "./tests/scenarios"
		}
		run.SHA = sha // record the resolved commit even if the build fails
		sourceDir := checkout
		if err := r.advance(storeCtx, &run, machine, runner.Building); err != nil {
			return r.fail(storeCtx, runCtx, run, machine, err)
		}
		if r.Dev {
			// Dev mode builds and runs from the live local repo, so uncommitted
			// fixtures and config are visible too.
			sourceDir = r.RepoURL
			if head, headErr := workspace.Head(runCtx, sourceDir); headErr != nil {
				return r.fail(storeCtx, runCtx, run, machine, headErr)
			} else {
				run.SHA = head
			}
			binary, err = r.Workspace.DevBinary(runCtx, r.RepoURL, sourceDir, pkg)
		} else {
			binary, err = r.Workspace.Binary(runCtx, r.RepoURL, checkout, sha, pkg)
		}
		if err != nil {
			return r.fail(storeCtx, runCtx, run, machine, err)
		}
		if plan.procs > 1 {
			ginkgo, ginkgoErr := r.buildGinkgo(runCtx, checkout, sourceDir, sha)
			if ginkgoErr != nil {
				return r.fail(storeCtx, runCtx, run, machine, ginkgoErr)
			}
			plan.ginkgo = ginkgo
		}
		dir = sourceDir
		// The suite being run decides its own ownership switches.
		for _, name := range []string{"gokata.yml", "config.yaml"} {
			configPath := filepath.Join(sourceDir, name)
			if _, err := os.Stat(configPath); err != nil {
				continue
			}
			cfg, err := config.Load(configPath)
			if err != nil {
				return r.fail(storeCtx, runCtx, run, machine, err)
			}
			opts.applyConfig(cfg)
			loaded, err := report.LoadTemplates(cfg.Plugins, sourceDir)
			if err != nil {
				return r.fail(storeCtx, runCtx, run, machine, err)
			}
			if loaded != nil {
				templates = loaded
			}
			break
		}
	} else {
		// A pre-built binary skips checkout/compile work but follows the same
		// state machine so clients see a consistent lifecycle.
		if err := r.advance(storeCtx, &run, machine, runner.Provisioning); err != nil {
			return r.fail(storeCtx, runCtx, run, machine, err)
		}
		timings.mark("provisioning")
		if err := r.advance(storeCtx, &run, machine, runner.Building); err != nil {
			return r.fail(storeCtx, runCtx, run, machine, err)
		}
	}
	return r.startWithBinary(runCtx, run, req, binary, dir, opts, templates, machine, timings, tel, plan)
}

// buildGinkgo compiles the suite-pinned CLI from the checkout, cached by SHA.
func (r *LocalRunner) buildGinkgo(ctx context.Context, checkout, sourceDir, sha string) (string, error) {
	if r.Dev {
		return r.Workspace.DevTool(ctx, r.RepoURL, sourceDir, ginkgoCLIPkg)
	}
	return r.Workspace.Tool(ctx, r.RepoURL, checkout, sha, ginkgoCLIPkg)
}

func (r *LocalRunner) startWithBinary(runCtx context.Context, run store.Run, req RunRequest, binary, dir string, opts runOptions, templates report.Templates, machine *runner.Machine, timings *runTimings, tel *workspace.Telemetry, plan runPlan) error {
	storeCtx := context.WithoutCancel(runCtx)
	timings.mark("building")
	if templates != nil {
		data, err := json.Marshal(templates)
		if err != nil {
			return r.fail(storeCtx, runCtx, run, machine, err)
		}
		if err := r.Store.PutArtifact(storeCtx, run.ID, report.TemplatesArtifact, data); err != nil {
			return r.fail(storeCtx, runCtx, run, machine, err)
		}
	}
	tmp, err := os.MkdirTemp("", "gokata-run-")
	if err != nil {
		return r.fail(storeCtx, runCtx, run, machine, err)
	}
	defer os.RemoveAll(tmp)
	eventsPath := filepath.Join(tmp, "events.jsonl")
	reportPath := filepath.Join(tmp, "ginkgo.json")

	mode := req.Mode
	if mode == "" {
		mode = "real"
	}
	owner, source := opts.eventsOwner, opts.dataSource
	if owner == "" {
		owner = "runner"
	}
	if source == "" {
		source = "auto"
	}
	dataEnv := opts.dataEnv
	if dataEnv == "" && opts.runContext != "" {
		for _, value := range req.Labels[opts.runContext] {
			dataEnv = value
			break
		}
	}
	if msg := stageFilterMismatch(opts.stageValues, req.Filter, dataEnv); msg != "" {
		fmt.Fprintf(os.Stderr, "serve: run %s: %s\n", run.ID, msg)
	}
	// Override both event names and clear any inherited data file: the suite
	// must use its own checkout, never the server host's fixtures.
	env := []string{
		"GOKATA_EVENTS_FILE=" + eventsPath,
		"GOKATA_MODE=" + mode, "GOKATA_EVENTS_OWNER=" + owner,
		"GOKATA_DATA_SOURCE=" + source, "GOKATA_DATA_FILE=",
	}
	// Always set DATA_ENV: inherited host/CI values must not select fixtures.
	env = append(env, "DATA_ENV="+dataEnv)
	args, execBinary, err := r.execArgs(plan, req, run, reportPath, binary, dir)
	if err != nil {
		return r.fail(storeCtx, runCtx, run, machine, err)
	}

	if owner == "runner" {
		if err := events.Reset(eventsPath); err != nil {
			return r.fail(storeCtx, runCtx, run, machine, err)
		}
		if err := events.Append(eventsPath, events.EventSuiteStart, map[string]any{"mode": mode}); err != nil {
			return r.fail(storeCtx, runCtx, run, machine, err)
		}
	}
	if err := r.advance(storeCtx, &run, machine, runner.Running); err != nil {
		return r.fail(storeCtx, runCtx, run, machine, err)
	}
	processStart := time.Now()
	result, err := (executor.Cmd{}).Execute(runCtx, executor.Request{
		Binary: execBinary, Args: args, Env: env, Dir: dir, KillGrace: r.KillGrace,
	})
	processEnd := time.Now()
	timings.mark("running")
	if err := r.advance(storeCtx, &run, machine, runner.Collecting); err != nil {
		return r.fail(storeCtx, runCtx, run, machine, err)
	}
	if owner == "runner" {
		if endErr := events.Append(eventsPath, events.EventSuiteEnd, nil); endErr != nil {
			fmt.Fprintf(os.Stderr, "serve: suite_end for %s: %v\n", run.ID, endErr)
		}
		if mergeErr := events.Merge(eventsPath); mergeErr != nil {
			fmt.Fprintf(os.Stderr, "serve: merge events for %s: %v\n", run.ID, mergeErr)
		}
	}
	if data, readErr := os.ReadFile(eventsPath); readErr == nil {
		_ = r.Store.PutArtifact(storeCtx, run.ID, "events.jsonl", data)
	}
	timings.mark("events")
	reportData, reportErr := os.ReadFile(reportPath)
	if reportErr == nil {
		_ = r.Store.PutArtifact(storeCtx, run.ID, "ginkgo.json", reportData)
		setup, busy, wall, teardown, slowest := executionStages(reportData, processStart, processEnd)
		timings.set("setup_ms", setup)
		timings.set("execute_busy_ms", busy)
		timings.set("execute_wall_ms", wall)
		timings.set("teardown_ms", teardown)
		if len(slowest) > 0 {
			timings.set("slowest_specs", slowest)
		}
	} else if len(result.Stderr) > 0 {
		// No report means no diagnosis otherwise: a compile failure, a panic
		// before the report hook, or a killed suite. Keep the bounded tail.
		_ = r.Store.PutArtifact(storeCtx, run.ID, "stderr.txt", result.Stderr)
	}
	timings.mark("report")
	status := "error"
	if err == nil {
		status = "failed"
		if result.ExitCode == 0 {
			status = "passed"
		}
	}
	// Outcome is Ginkgo-derived when a report is available; exit code is only
	// the fallback for a suite that did not write one. The actual seed is
	// recorded even when the process failed to start cleanly.
	if reportErr == nil {
		var records []events.Record
		if eventData, e := os.ReadFile(eventsPath); e == nil {
			records, _ = events.Parse(eventData)
		}
		if parsed, nerr := report.Normalize(run.ID, reportData, records); nerr == nil {
			if parsed.Seed != 0 {
				run.Seed = parsed.Seed
			}
			if err == nil {
				status = parsed.Status
			}
		}
	}
	if errors.Is(context.Cause(runCtx), errRunTimeout) {
		status = string(runner.TimedOut)
		_ = r.Store.PutArtifact(storeCtx, run.ID, "timeout.txt", []byte(timeoutText(runCtx)))
	}
	timings.mark("artifacts")
	if data, jsonErr := json.MarshalIndent(timings.report(tel.Snapshot()), "", "  "); jsonErr == nil {
		_ = r.Store.PutArtifact(storeCtx, run.ID, "timings.json", data)
	}
	return r.finish(storeCtx, run, machine, status, err)
}

// fail records an infrastructure failure; a fired deadline is its own outcome.
func (r *LocalRunner) fail(ctx, runCtx context.Context, run store.Run, machine *runner.Machine, err error) error {
	status := "error"
	if errors.Is(err, errRunTimeout) || errors.Is(context.Cause(runCtx), errRunTimeout) {
		status = string(runner.TimedOut)
		_ = r.Store.PutArtifact(ctx, run.ID, "timeout.txt", []byte(timeoutText(runCtx)))
	}
	return r.finish(ctx, run, machine, status, err)
}

func timeoutText(ctx context.Context) string {
	if cause := context.Cause(ctx); cause != nil {
		return cause.Error()
	}
	return "run deadline exceeded"
}

// stageFilterMismatch reports a filter selecting one stage while fixtures come
// from another; the suite would run with mismatched fixtures. Ginkgo label
// filters are flat: terms are ANDed on commas, ORed on |, and ! negates. Only
// bare terms matching a stage value other than dataEnv warn.
func stageFilterMismatch(stageValues []string, filter, dataEnv string) string {
	if filter == "" || dataEnv == "" || len(stageValues) == 0 {
		return ""
	}
	stages := map[string]bool{}
	for _, v := range stageValues {
		stages[v] = true
	}
	for _, term := range filterTerms(filter) {
		if strings.HasPrefix(term, "!") {
			continue
		}
		if stages[term] && term != dataEnv {
			return fmt.Sprintf("filter selects stage %q but DATA_ENV=%q; fixtures come from %q",
				term, dataEnv, dataEnv)
		}
	}
	return ""
}

// filterTerms splits a Ginkgo label filter into terms (comma is AND, | is OR,
// ! negates and stays attached so callers can skip exclusions).
func filterTerms(filter string) []string {
	split := strings.FieldsFunc(filter, func(r rune) bool { return r == ',' || r == '|' })
	terms := make([]string, 0, len(split))
	for _, term := range split {
		if term = strings.TrimSpace(term); term != "" {
			terms = append(terms, term)
		}
	}
	return terms
}

// advance moves the machine and persists the intermediate status unless
// cancellation already made the run terminal.
func (r *LocalRunner) advance(ctx context.Context, run *store.Run, machine *runner.Machine, to runner.State) error {
	if err := machine.Advance(to); err != nil {
		return err
	}
	current, err := r.Store.Get(ctx, run.ID)
	if err == nil && terminal(current.Status) {
		return fmt.Errorf("serve: run %s is already %s", run.ID, current.Status)
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	run.Status = string(to)
	run.UpdatedAt = time.Now().UTC()
	return r.Store.Put(ctx, *run)
}

// finish persists a terminal status unless a cancellation already did.
func (r *LocalRunner) finish(ctx context.Context, run store.Run, machine *runner.Machine, status string, err error) error {
	current, getErr := r.Store.Get(ctx, run.ID)
	if getErr == nil && terminal(current.Status) {
		return err
	}
	if err != nil {
		_ = r.Store.PutArtifact(ctx, run.ID, "error.txt", []byte(err.Error()))
	}
	if machine != nil {
		if advErr := machine.Advance(runner.State(status)); advErr != nil {
			return advErr
		}
	}
	run.Status, run.UpdatedAt = status, time.Now().UTC()
	if putErr := r.Store.Put(ctx, run); putErr != nil {
		return putErr
	}
	return err
}

// Deadline implements DeadlineController.
func (r *LocalRunner) Deadline(id string) (limit, remaining time.Duration, err error) {
	r.mu.Lock()
	clock := r.clocks[id]
	r.mu.Unlock()
	if clock == nil {
		return 0, 0, fmt.Errorf("%w: run %s is not live", store.ErrNotFound, id)
	}
	limit, remaining = clock.current()
	return limit, remaining, nil
}

// SetDeadline implements DeadlineController.
func (r *LocalRunner) SetDeadline(id string, limit time.Duration) (time.Duration, error) {
	r.mu.Lock()
	clock := r.clocks[id]
	r.mu.Unlock()
	if clock == nil {
		return 0, fmt.Errorf("%w: run %s is not live", store.ErrNotFound, id)
	}
	return clock.set(limit)
}

// Names implements ProjectLister.
func (r *LocalRunner) Names() []string {
	if r.Project == "" {
		return nil
	}
	return []string{r.Project}
}

// Refs implements ProjectRefs.
func (r *LocalRunner) Refs(ctx context.Context, project string, refresh bool) (workspace.Refs, error) {
	if project != "" && r.Project != "" && project != r.Project {
		return workspace.Refs{}, fmt.Errorf("%w %q", ErrUnknownProject, project)
	}
	if r.Workspace == nil || r.RepoURL == "" {
		return workspace.Refs{}, fmt.Errorf("serve: this runner has no repository")
	}
	return r.Workspace.Refs(ctx, r.RepoURL, r.Auth, r.DefaultRef, refresh)
}

// DefaultBranch implements ProjectDefaults.
func (r *LocalRunner) DefaultBranch(project string) string {
	if project != "" && r.Project != "" && project != r.Project {
		return ""
	}
	return r.DefaultRef
}

func (r *LocalRunner) Cancel(ctx context.Context, id string) error {
	r.mu.Lock()
	cancel := r.cancel[id]
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	run, err := r.Store.Get(ctx, id)
	if err != nil {
		return err
	}
	// A Ginkgo-derived outcome must not be overwritten by a late cancel.
	if terminal(run.Status) {
		return nil
	}
	run.Status = "cancelled"
	run.UpdatedAt = time.Now().UTC()
	return r.Store.Put(ctx, run)
}
