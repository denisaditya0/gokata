package executor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// TestHelperProcess runs only as a child of the tests below.
func TestHelperProcess(t *testing.T) {
	mode := os.Getenv("GO_EXEC_HELPER")
	if mode == "" {
		return
	}
	switch mode {
	case "ok":
		fmt.Println("hello")
	case "fail":
		fmt.Fprintln(os.Stderr, "bad")
		os.Exit(3)
	case "sleep":
		time.Sleep(3 * time.Second)
	case "partial":
		fmt.Println("before timeout")
		time.Sleep(3 * time.Second)
	case "large":
		chunk := strings.Repeat("x", 1023)
		for i := 0; i < 512; i++ {
			fmt.Println(chunk)
		}
	case "envcheck":
		for _, name := range []string{"GOKATA_AUTH_PASSWORD", "GOKATA_GIT_TOKEN_FILE", "GIT_ASKPASS", "GIT_SSH_COMMAND"} {
			if os.Getenv(name) != "" {
				fmt.Println("LEAK")
			}
		}
	}
	os.Exit(0)
}

func TestInheritedEnvDropsAuthVars(t *testing.T) {
	t.Setenv("GOKATA_AUTH_USER", "admin")
	t.Setenv("GOKATA_AUTH_PASSWORD", "secretvalue")
	t.Setenv("gokata_auth_password", "secretvalue")
	t.Setenv("GOKATA_KEEP", "yes")
	joined := strings.ToLower(strings.Join(inheritedEnv(), "\n"))
	for _, name := range []string{"gokata_auth_user", "gokata_auth_password", "gokata_auth_password_file"} {
		if strings.Contains(joined, name+"=") {
			t.Errorf("auth variable %s passed to suite", name)
		}
	}
	if !strings.Contains(joined, "gokata_keep=yes") {
		t.Error("unrelated environment lost")
	}
	for _, name := range []string{"gokata_git_token_file", "git_askpass", "git_ssh_command"} {
		if strings.Contains(joined, name+"=") {
			t.Errorf("credential variable %s passed to suite", name)
		}
	}
}

func TestExecuteDropsAuthVars(t *testing.T) {
	t.Setenv("GOKATA_AUTH_PASSWORD", "secretvalue")
	t.Setenv("GOKATA_GIT_TOKEN_FILE", "/run/secrets/token")
	t.Setenv("GIT_ASKPASS", "/usr/local/bin/gokata")
	t.Setenv("GIT_SSH_COMMAND", "ssh -i /run/secrets/key")
	req := Request{
		Binary: os.Args[0],
		Args:   []string{"-test.run=^TestHelperProcess$", "--"},
		Env:    []string{"GO_EXEC_HELPER=envcheck"},
	}
	result, err := (Cmd{}).Execute(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(result.Stdout), "LEAK") {
		t.Error("child inherited a credential variable")
	}
}

func helperRequest(mode string, timeout time.Duration) Request {
	return Request{
		Binary:  os.Args[0],
		Args:    []string{"-test.run=^TestHelperProcess$", "--"},
		Env:     []string{"GO_EXEC_HELPER=" + mode},
		Timeout: timeout,
	}
}

func TestExecuteTerminatesOnDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	result, err := (Cmd{}).Execute(ctx, Request{
		Binary:    os.Args[0],
		Args:      []string{"-test.run=^TestHelperProcess$", "--"},
		Env:       []string{"GO_EXEC_HELPER=sleep"},
		KillGrace: 100 * time.Millisecond,
	})
	if err == nil {
		t.Fatal("a deadline must be an error")
	}
	if !result.Terminated {
		t.Error("result.Terminated = false")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("termination took %s", elapsed)
	}
}

func TestCmdBoundsLargeOutputToTail(t *testing.T) {
	result, err := (Cmd{}).Execute(context.Background(), helperRequest("large", 0))
	if err != nil {
		t.Fatal(err)
	}
	if result.ExitCode != 0 {
		t.Errorf("exit = %d, want 0", result.ExitCode)
	}
	if got := len(result.Stdout); got > maxCapturedOutput {
		t.Errorf("stdout = %d bytes, want at most the %d-byte tail", got, maxCapturedOutput)
	}
	if got := len(result.Stdout); got < maxCapturedOutput/2 {
		t.Errorf("stdout = %d bytes, tail too small", got)
	}
	if strings.Trim(string(result.Stdout), "x\n") != "" {
		t.Errorf("tail contains bytes the helper never wrote")
	}
}

func TestCmdExecute(t *testing.T) {
	r, err := (Cmd{}).Execute(context.Background(), helperRequest("ok", 5*time.Second))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if r.ExitCode != 0 || !strings.Contains(string(r.Stdout), "hello") {
		t.Errorf("result = %+v", r)
	}
}

func TestCmdKeepsNonZeroExitAsOutcome(t *testing.T) {
	r, err := (Cmd{}).Execute(context.Background(), helperRequest("fail", 5*time.Second))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if r.ExitCode != 3 || !strings.Contains(string(r.Stderr), "bad") {
		t.Errorf("result = %+v", r)
	}
}

func TestCmdTimeoutIsExecutorError(t *testing.T) {
	_, err := (Cmd{}).Execute(context.Background(), helperRequest("sleep", 50*time.Millisecond))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline exceeded, got %v", err)
	}
}

func TestCmdTimeoutKeepsPartialOutput(t *testing.T) {
	// 1s: enough for the helper process to start and print on slow hosts
	// (Windows cold start can exceed 100ms); the helper sleeps 3s, so it is
	// still running when the timeout fires.
	r, err := (Cmd{}).Execute(context.Background(), helperRequest("partial", time.Second))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline exceeded, got %v", err)
	}
	if !strings.Contains(string(r.Stdout), "before timeout") {
		t.Errorf("partial stdout lost: %q", r.Stdout)
	}
	if r.Duration <= 0 {
		t.Error("duration not recorded")
	}
}

func TestCmdRejectsEmptyBinary(t *testing.T) {
	if _, err := (Cmd{}).Execute(context.Background(), Request{}); err == nil {
		t.Error("empty binary must fail")
	}
}
