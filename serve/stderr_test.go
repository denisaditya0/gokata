package serve

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/denisaditya0/gokata/runner"
	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/workspace"
)

func buildStderrBinary(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not available")
	}
	dir := t.TempDir()
	source := `package main

import (
	"os"
	"strings"
)

func main() {
	os.Stderr.WriteString(strings.Repeat("noise\n", 20000))
	os.Stderr.WriteString("boom: suite died before writing a report\n")
	os.Exit(1)
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "stderr-suite")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", bin, "main.go")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build stderr suite: %v: %s", err, out)
	}
	return bin
}

func TestRunnerStoresStderrWhenNoReport(t *testing.T) {
	bin := buildStderrBinary(t)
	ctx := context.Background()
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run := store.Run{ID: "run-stderr", Status: "queued", CreatedAt: time.Now().UTC()}
	if err := st.Put(ctx, run); err != nil {
		t.Fatal(err)
	}

	r := &LocalRunner{Store: st}
	machine := runner.New()
	for _, state := range []runner.State{runner.Validating, runner.Provisioning, runner.Building} {
		if err := machine.Advance(state); err != nil {
			t.Fatalf("advance to %s: %v", state, err)
		}
	}
	if err := r.startWithBinary(ctx, run, RunRequest{Mode: "real"}, bin, t.TempDir(),
		runOptions{}, nil, machine, newRunTimings(), workspace.NewTelemetry(),
		runPlan{procs: 1}); err != nil {
		t.Fatalf("startWithBinary: %v", err)
	}

	stored, err := st.Get(ctx, run.ID)
	if err != nil || stored.Status != "failed" {
		t.Errorf("stored run = %+v, %v; want failed (exit 1, no report)", stored, err)
	}
	raw, err := st.GetArtifact(ctx, run.ID, "stderr.txt")
	if err != nil {
		t.Fatalf("stderr artifact: %v", err)
	}
	if !strings.Contains(string(raw), "boom: suite died before writing a report") {
		t.Errorf("stderr artifact lost the tail:\n%s", raw)
	}
	if len(raw) > 64<<10 {
		t.Errorf("stderr artifact is not bounded: %d bytes", len(raw))
	}
	if _, err := st.GetArtifact(ctx, run.ID, "ginkgo.json"); err == nil {
		t.Error("a report artifact was stored for a suite that wrote none")
	}
}
