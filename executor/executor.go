package executor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"
)

// Request describes one suite process. Args are passed as-is; no shell is
// involved, so arguments never need shell quoting.
type Request struct {
	Binary  string
	Args    []string
	Env     []string
	Dir     string
	Timeout time.Duration
}

// Result keeps the test outcome (exit code) separate from executor errors.
type Result struct {
	ExitCode int
	Stdout   []byte
	Stderr   []byte
	Duration time.Duration
}

// Executor spawns a suite binary and returns its outcome.
type Executor interface {
	Execute(context.Context, Request) (Result, error)
}

// Cmd is the local-process implementation.
type Cmd struct{}

func (Cmd) Execute(ctx context.Context, req Request) (Result, error) {
	if req.Binary == "" {
		return Result{}, errors.New("executor: empty binary")
	}
	if req.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}

	start := time.Now()
	cmd := exec.CommandContext(ctx, req.Binary, req.Args...)
	cmd.Dir = req.Dir
	if len(req.Env) > 0 {
		cmd.Env = append(os.Environ(), req.Env...)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	result := Result{
		Stdout:   stdout.Bytes(),
		Stderr:   stderr.Bytes(),
		Duration: time.Since(start),
	}
	if ctx.Err() != nil {
		return result, fmt.Errorf("executor: %s: %w", req.Binary, ctx.Err())
	}
	if err == nil {
		return result, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		result.ExitCode = exit.ExitCode()
		return result, nil
	}
	return Result{}, fmt.Errorf("executor: %s: %w", req.Binary, err)
}
