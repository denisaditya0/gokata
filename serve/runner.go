package serve

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/executor"
	"github.com/denisaditya0/gokata/report"
	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/workspace"
)

// RunRequest is the POST /runs body.
type RunRequest struct {
	Ref            string              `json:"ref"`
	Mode           string              `json:"mode"`
	Filter         string              `json:"filter"`
	Labels         map[string][]string `json:"labels,omitempty"`
	Emits          []string            `json:"emits,omitempty"`
	Procs          int                 `json:"procs,omitempty"`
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

// LocalRunner executes a compiled suite binary through the Executor port.
type LocalRunner struct {
	Binary string
	Store  store.Store

	// Workspace mode: clone by ref, build the suite binary, run in the checkout.
	Workspace *workspace.Workspace
	RepoURL   string
	SuitePkg  string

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

	mu     sync.Mutex
	cancel map[string]context.CancelFunc
}

// runOptions is resolved per run: checkout config overrides server flags in
// workspace mode, so a client can opt into hooks-owned events or fixtures.
type runOptions struct {
	eventsOwner string
	dataSource  string
	dataEnv     string
	runContext  string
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
	}
}

// ValidateRequest requires a ref only when the workspace runner is active.
func (r *LocalRunner) ValidateRequest(req RunRequest) error {
	if r.Workspace != nil && req.Ref == "" {
		return fmt.Errorf("ref is required with the workspace runner")
	}
	return nil
}

func (r *LocalRunner) Start(ctx context.Context, run store.Run, req RunRequest) error {
	if r.Binary == "" && r.Workspace == nil {
		return fmt.Errorf("serve: no suite binary configured")
	}
	// Register cancellation before any fetch/build work so a client can stop it.
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	r.mu.Lock()
	if r.cancel == nil {
		r.cancel = map[string]context.CancelFunc{}
	}
	r.cancel[run.ID] = cancel
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.cancel, run.ID)
		r.mu.Unlock()
	}()

	storeCtx := context.WithoutCancel(ctx)
	opts := runOptions{
		eventsOwner: r.EventsOwner, dataSource: r.DataSource,
		dataEnv: r.DataEnv, runContext: r.RunContext,
	}
	binary, dir := r.Binary, r.Dir
	var templates report.Templates
	if r.Workspace != nil {
		// Workspace runs always scope report templates to the checkout, even
		// when it declares none, so server-startup templates cannot leak in.
		templates = report.Templates{}
		checkout, sha, err := r.Workspace.Checkout(runCtx, r.RepoURL, req.Ref)
		if err != nil {
			return r.finish(storeCtx, run, "error", err)
		}
		pkg := r.SuitePkg
		if pkg == "" {
			pkg = "./tests/scenarios"
		}
		run.SHA = sha // record the resolved commit even if the build fails
		sourceDir := checkout
		if r.Dev {
			// Dev mode builds and runs from the live local repo, so uncommitted
			// fixtures and config are visible too.
			sourceDir = r.RepoURL
			if head, headErr := workspace.Head(runCtx, sourceDir); headErr != nil {
				return r.finish(storeCtx, run, "error", headErr)
			} else {
				run.SHA = head
			}
			binary, err = r.Workspace.DevBinary(runCtx, sourceDir, pkg)
		} else {
			binary, err = r.Workspace.Binary(runCtx, checkout, sha, pkg)
		}
		if err != nil {
			return r.finish(storeCtx, run, "error", err)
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
				return r.finish(storeCtx, run, "error", err)
			}
			opts.applyConfig(cfg)
			loaded, err := report.LoadTemplates(cfg.Plugins, sourceDir)
			if err != nil {
				return r.finish(storeCtx, run, "error", err)
			}
			if loaded != nil {
				templates = loaded
			}
			break
		}
	}
	return r.startWithBinary(runCtx, run, req, binary, dir, opts, templates)
}

func (r *LocalRunner) startWithBinary(ctx context.Context, run store.Run, req RunRequest, binary, dir string, opts runOptions, templates report.Templates) error {
	storeCtx := context.WithoutCancel(ctx)
	if templates != nil {
		data, err := json.Marshal(templates)
		if err != nil {
			return r.finish(storeCtx, run, "error", err)
		}
		if err := r.Store.PutArtifact(storeCtx, run.ID, report.TemplatesArtifact, data); err != nil {
			return r.finish(storeCtx, run, "error", err)
		}
	}
	tmp, err := os.MkdirTemp("", "gokata-run-")
	if err != nil {
		return r.finish(storeCtx, run, "error", err)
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
	// Override both event names and clear any inherited data file: the suite
	// must use its own checkout, never the server host's fixtures.
	env := []string{
		"EVENTS_FILE=" + eventsPath, "GOKATA_EVENTS_FILE=" + eventsPath,
		"GOKATA_MODE=" + mode, "GOKATA_EVENTS_OWNER=" + owner,
		"GOKATA_DATA_SOURCE=" + source, "GOKATA_DATA_FILE=",
	}
	// Always set DATA_ENV: inherited host/CI values must not select fixtures.
	env = append(env, "DATA_ENV="+dataEnv)
	args := []string{"--ginkgo.json-report=" + reportPath}
	if req.Filter != "" {
		args = append(args, "--ginkgo.label-filter="+req.Filter)
	}

	if owner == "runner" {
		if err := events.Truncate(eventsPath); err != nil {
			return r.finish(storeCtx, run, "error", err)
		}
		if err := events.Append(eventsPath, events.EventSuiteStart, map[string]any{"mode": mode}); err != nil {
			return r.finish(storeCtx, run, "error", err)
		}
	}
	result, err := (executor.Cmd{}).Execute(ctx, executor.Request{
		Binary: binary, Args: args, Env: env, Dir: dir,
	})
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
	if data, readErr := os.ReadFile(reportPath); readErr == nil {
		_ = r.Store.PutArtifact(storeCtx, run.ID, "ginkgo.json", data)
	}
	status := "error"
	if err == nil {
		status = "failed"
		if result.ExitCode == 0 {
			status = "passed"
		}
		// Outcome is Ginkgo-derived when a report is available; exit code is
		// only the fallback for a suite that did not write one.
		if raw, readErr := os.ReadFile(reportPath); readErr == nil {
			var records []events.Record
			if eventData, e := os.ReadFile(eventsPath); e == nil {
				records, _ = events.Parse(eventData)
			}
			if parsed, nerr := report.Normalize(run.ID, raw, records); nerr == nil {
				status = parsed.Status
			}
		}
	}
	return r.finish(storeCtx, run, status, err)
}

// finish persists a terminal status unless a cancellation already did.
func (r *LocalRunner) finish(ctx context.Context, run store.Run, status string, err error) error {
	current, getErr := r.Store.Get(ctx, run.ID)
	if getErr == nil && terminal(current.Status) {
		return err
	}
	if err != nil {
		_ = r.Store.PutArtifact(ctx, run.ID, "error.txt", []byte(err.Error()))
	}
	run.Status, run.UpdatedAt = status, time.Now().UTC()
	if putErr := r.Store.Put(ctx, run); putErr != nil {
		return putErr
	}
	return err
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
