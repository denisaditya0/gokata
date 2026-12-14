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

// LocalRunner executes a compiled suite binary through the Executor port.
type LocalRunner struct {
	Binary string
	Store  store.Store

	mu     sync.Mutex
	cancel map[string]context.CancelFunc
}

func (r *LocalRunner) Start(ctx context.Context, run store.Run, req RunRequest) error {
	if r.Binary == "" {
		return fmt.Errorf("serve: no suite binary configured")
	}
	tmp, err := os.MkdirTemp("", "gokata-run-")
	if err != nil {
		return fmt.Errorf("serve: run temp dir: %w", err)
	}
	defer os.RemoveAll(tmp)
	eventsPath := filepath.Join(tmp, "events.jsonl")
	reportPath := filepath.Join(tmp, "ginkgo.json")

	mode := req.Mode
	if mode == "" {
		mode = "real"
	}
	env := []string{"EVENTS_FILE=" + eventsPath, "GOKATA_MODE=" + mode}
	var args []string
	args = append(args, "--ginkgo.json-report="+reportPath)
	if req.Filter != "" {
		args = append(args, "--ginkgo.label-filter="+req.Filter)
	}
	if req.Procs > 1 {
		args = append(args, fmt.Sprintf("--ginkgo.procs=%d", req.Procs))
	}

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

	result, err := (executor.Cmd{}).Execute(runCtx, executor.Request{
		Binary: r.Binary, Args: args, Env: env,
	})
	// The HTTP request context is canceled when the handler returns, but
	// persisting a finished run must outlive it.
	storeCtx := context.WithoutCancel(ctx)
	if data, readErr := os.ReadFile(eventsPath); readErr == nil {
		_ = r.Store.PutArtifact(storeCtx, run.ID, "events.jsonl", data)
	}
	if data, readErr := os.ReadFile(reportPath); readErr == nil {
		_ = r.Store.PutArtifact(storeCtx, run.ID, "ginkgo.json", data)
	}
	run.Status = "error"
	if err == nil {
		run.Status = "failed"
		if result.ExitCode == 0 {
			run.Status = "passed"
		}
	}
	run.UpdatedAt = time.Now().UTC()
	if putErr := r.Store.Put(storeCtx, run); putErr != nil {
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
