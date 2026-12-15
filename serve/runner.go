package serve

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/denisaditya0/gokata/executor"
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

	mu     sync.Mutex
	cancel map[string]context.CancelFunc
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
	binary, dir := r.Binary, ""
	if r.Workspace != nil {
		checkout, sha, err := r.Workspace.Checkout(runCtx, r.RepoURL, req.Ref)
		if err != nil {
			return r.finish(storeCtx, run, "error", err)
		}
		pkg := r.SuitePkg
		if pkg == "" {
			pkg = "./tests/scenarios"
		}
		run.SHA = sha // record the resolved commit even if the build fails
		binary, err = r.Workspace.Binary(runCtx, checkout, sha, pkg)
		if err != nil {
			return r.finish(storeCtx, run, "error", err)
		}
		dir = checkout
	}
	return r.startWithBinary(runCtx, run, req, binary, dir)
}

func (r *LocalRunner) startWithBinary(ctx context.Context, run store.Run, req RunRequest, binary, dir string) error {
	storeCtx := context.WithoutCancel(ctx)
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
	env := []string{"EVENTS_FILE=" + eventsPath, "GOKATA_MODE=" + mode}
	args := []string{"--ginkgo.json-report=" + reportPath}
	if req.Filter != "" {
		args = append(args, "--ginkgo.label-filter="+req.Filter)
	}

	result, err := (executor.Cmd{}).Execute(ctx, executor.Request{
		Binary: binary, Args: args, Env: env, Dir: dir,
	})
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
