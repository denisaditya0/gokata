package executor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/denisaditya0/gokata/secrets"
)

// Request describes one suite process. Args are passed as-is; no shell is
// involved, so arguments never need shell quoting.
type Request struct {
	Binary  string
	Args    []string
	Env     []string
	Dir     string
	Timeout time.Duration
	// KillGrace is how long a terminate signal may take before the process
	// tree is killed. Zero kills immediately.
	KillGrace time.Duration
}

// Result keeps the test outcome (exit code) separate from executor errors.
type Result struct {
	ExitCode int
	Stdout   []byte
	Stderr   []byte
	Duration time.Duration
	// Terminated reports that the context ended and the process was stopped.
	Terminated bool
}

// Executor spawns a suite binary and returns its outcome.
type Executor interface {
	Execute(context.Context, Request) (Result, error)
}

// inheritedEnv drops credentials before a suite subprocess: the REST server's
// own auth, git tokens and the ssh command that points at a project key.
func inheritedEnv() []string {
	out := []string{}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if secrets.ReservedEnv(name) || strings.EqualFold(name, "GIT_SSH_COMMAND") {
			continue
		}
		out = append(out, entry)
	}
	return out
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
	cmd := exec.Command(req.Binary, req.Args...)
	cmd.Dir = req.Dir
	cmd.Env = append(inheritedEnv(), req.Env...)
	// Own the pipes: with an io.Writer, Wait also waits for the copy goroutines,
	// so a killed suite that leaked a handle would delay the run. Reading them
	// ourselves keeps termination prompt and bounds output collection.
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		return Result{}, fmt.Errorf("executor: %s: %w", req.Binary, err)
	}
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		return Result{}, fmt.Errorf("executor: %s: %w", req.Binary, err)
	}
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW
	stdout := newTailBuffer(maxCapturedOutput)
	stderr := newTailBuffer(maxCapturedOutput)
	var readers sync.WaitGroup
	readers.Add(2)
	go func() {
		defer readers.Done()
		_, _ = io.Copy(stdout, stdoutR)
	}()
	go func() {
		defer readers.Done()
		_, _ = io.Copy(stderr, stderrR)
	}()
	configureTermination(cmd)

	if err := cmd.Start(); err != nil {
		_ = stdoutW.Close()
		_ = stderrW.Close()
		_ = stdoutR.Close()
		_ = stderrR.Close()
		readers.Wait()
		return Result{}, fmt.Errorf("executor: %s: %w", req.Binary, err)
	}
	_ = stdoutW.Close()
	_ = stderrW.Close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	var waitErr error
	terminated := false
	select {
	case waitErr = <-done:
	case <-ctx.Done():
		terminated = true
		if gracefulStop(cmd) && req.KillGrace > 0 {
			timer := time.NewTimer(req.KillGrace)
			select {
			case waitErr = <-done:
				timer.Stop()
			case <-timer.C:
				forceStop(cmd)
				waitErr = <-done
			}
		} else {
			forceStop(cmd)
			waitErr = <-done
		}
	}

	collected := make(chan struct{})
	go func() {
		readers.Wait()
		close(collected)
	}()
	// A clean exit drains fully; a stopped process gets a short collection
	// window. Captured output is capped by tailBuffer either way.
	window := 30 * time.Second
	if terminated {
		window = 250 * time.Millisecond
	}
	select {
	case <-collected:
	case <-time.After(window):
		_ = stdoutR.Close()
		_ = stderrR.Close()
		<-collected
	}

	result := Result{
		Stdout:     stdout.Bytes(),
		Stderr:     stderr.Bytes(),
		Duration:   time.Since(start),
		Terminated: terminated,
	}
	if terminated {
		cause := context.Cause(ctx)
		if cause == nil {
			cause = ctx.Err()
		}
		return result, fmt.Errorf("executor: %s: %w", req.Binary, cause)
	}
	if waitErr == nil {
		return result, nil
	}
	var exit *exec.ExitError
	if errors.As(waitErr, &exit) {
		result.ExitCode = exit.ExitCode()
		return result, nil
	}
	return Result{}, fmt.Errorf("executor: %s: %w", req.Binary, waitErr)
}
