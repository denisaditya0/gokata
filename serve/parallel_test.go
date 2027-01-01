package serve

import (
	"context"
	"encoding/json"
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

func buildFakeGinkgo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not available")
	}
	dir := t.TempDir()
	source := `package main

import (
	"encoding/json"
	"os"
	"strings"
)

func main() {
	report, procs, suite := "", "", ""
	for _, arg := range os.Args[1:] {
		switch {
		case strings.HasPrefix(arg, "--json-report="):
			report = strings.TrimPrefix(arg, "--json-report=")
		case strings.HasPrefix(arg, "--procs="):
			procs = strings.TrimPrefix(arg, "--procs=")
		case !strings.HasPrefix(arg, "-"):
			suite = arg
		}
	}
	if report == "" || procs == "" || suite == "" {
		os.Exit(2)
	}
	data, _ := json.Marshal(map[string]any{
		"SuiteDescription": "fake-ginkgo",
		"SuiteSucceeded":   true,
		"SuiteConfig":      map[string]any{"RandomSeed": 4242},
		"SpecReports":      []any{map[string]any{"LeafNodeText": "Parallel", "State": "passed"}},
		"EchoProcs":        procs,
		"EchoSuite":        suite,
	})
	if err := os.WriteFile(report, data, 0644); err != nil {
		os.Exit(3)
	}
	if path := os.Getenv("GOKATA_EVENTS_FILE"); path != "" {
		file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
		if err == nil {
			_, _ = file.WriteString("{\"type\":\"scenario_end\",\"timestamp\":\"2026-12-22T00:00:00Z\",\"data\":{\"name\":\"Parallel\",\"status\":\"passed\"}}\n")
			_ = file.Close()
		}
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "fake-ginkgo")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", bin, "main.go")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake ginkgo: %v: %s", err, out)
	}
	return bin
}

func TestGinkgoCLIArgs(t *testing.T) {
	got := ginkgoCLIArgs(3, "/tmp/report.json", "smoke", 42, 2, "suite.test")
	want := []string{
		"--procs=3", "--json-report=/tmp/report.json", "--label-filter=smoke",
		"--seed=42", "--flake-attempts=2", "suite.test",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("args = %v, want %v", got, want)
	}
	got = ginkgoCLIArgs(2, "/r.json", "", 0, 0, "s.test")
	want = []string{"--procs=2", "--json-report=/r.json", "s.test"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("minimal args = %v, want %v", got, want)
	}
}

func TestProcsFor(t *testing.T) {
	if _, err := (&LocalRunner{}).procsFor(2); err == nil {
		t.Error("parallel run without a workspace must fail")
	}
	if _, err := (&LocalRunner{Workspace: &workspace.Workspace{}}).procsFor(-1); err == nil {
		t.Error("negative procs must fail")
	}
	r := &LocalRunner{Workspace: &workspace.Workspace{}, MaxProcs: 2}
	for requested, want := range map[int]int{0: 1, 1: 1, 2: 2, 8: 2} {
		got, err := r.procsFor(requested)
		if err != nil || got != want {
			t.Errorf("procsFor(%d) = %d, %v; want %d", requested, got, err, want)
		}
	}
}

func TestStageFilterMismatch(t *testing.T) {
	values := []string{"sit", "staging"}
	cases := []struct {
		filter, dataEnv, want string
	}{
		{"staging", "sit", `filter selects stage "staging" but DATA_ENV="sit"`},
		{"sit", "sit", ""},
		{"smoke", "sit", ""},
		{"sit,smoke", "sit", ""},
		{"staging|smoke", "sit", `filter selects stage "staging"`},
		{"!staging", "sit", ""},
		{"", "sit", ""},
		{"staging", "", ""},
	}
	for _, tc := range cases {
		got := stageFilterMismatch(values, tc.filter, tc.dataEnv)
		if tc.want == "" && got != "" {
			t.Errorf("mismatch(%q,%q) = %q, want none", tc.filter, tc.dataEnv, got)
		}
		if tc.want != "" && !strings.Contains(got, tc.want) {
			t.Errorf("mismatch(%q,%q) = %q, want containing %q", tc.filter, tc.dataEnv, got, tc.want)
		}
	}
	if got := stageFilterMismatch(nil, "staging", "sit"); got != "" {
		t.Errorf("no stage values declared must stay silent, got %q", got)
	}
}

func TestExecArgsRequiresGinkgoForParallel(t *testing.T) {
	r := &LocalRunner{}
	if _, _, err := r.execArgs(runPlan{procs: 2}, RunRequest{}, store.Run{}, "/r.json", "/x/suite.test", "/x"); err == nil {
		t.Error("parallel execArgs without a CLI must fail")
	}
}

func TestParallelRunUsesGinkgoCLI(t *testing.T) {
	cli := buildFakeGinkgo(t)
	ctx := context.Background()
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	suitePath := filepath.Join(dir, "suite.test")
	if err := os.WriteFile(suitePath, []byte("fake suite"), 0644); err != nil {
		t.Fatal(err)
	}
	run := store.Run{ID: "run-parallel", Status: "queued", CreatedAt: time.Now().UTC()}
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
	err = r.startWithBinary(ctx, run, RunRequest{Mode: "real"}, suitePath, dir,
		runOptions{}, nil, machine, newRunTimings(), workspace.NewTelemetry(),
		runPlan{procs: 2, ginkgo: cli})
	if err != nil {
		t.Fatalf("startWithBinary: %v", err)
	}

	stored, err := st.Get(ctx, run.ID)
	if err != nil || stored.Status != "passed" {
		t.Fatalf("stored run = %+v, %v", stored, err)
	}
	raw, err := st.GetArtifact(ctx, run.ID, "ginkgo.json")
	if err != nil {
		t.Fatal(err)
	}
	var echo struct {
		EchoProcs string
		EchoSuite string
	}
	if err := json.Unmarshal(raw, &echo); err != nil {
		t.Fatal(err)
	}
	if echo.EchoProcs != "2" {
		t.Errorf("CLI procs = %q, want 2", echo.EchoProcs)
	}
	if echo.EchoSuite != "suite.test" || filepath.IsAbs(echo.EchoSuite) {
		t.Errorf("CLI suite argument = %q, want the relative suite.test", echo.EchoSuite)
	}

	stream, err := st.GetArtifact(ctx, run.ID, "events.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	text := string(stream)
	for _, want := range []string{"suite_start", "scenario_end", "suite_end"} {
		if !strings.Contains(text, want) {
			t.Errorf("event stream missing %q:\n%s", want, text)
		}
	}
}
