package serve

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/report"
	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/suite"
	"github.com/denisaditya0/gokata/workspace"
)

func gitSuiteFixture(t *testing.T) (string, string) {
	t.Helper()
	return gitSuiteFixtureSleeping(t, 0)
}

// gitSuiteFixtureSleeping builds a fixture suite whose one test sleeps, so a
// deadline can fire while it runs.
func gitSuiteFixtureSleeping(t *testing.T, sleep time.Duration) (string, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "test")
	if err := os.MkdirAll(filepath.Join(dir, "tests", "scenarios"), 0755); err != nil {
		t.Fatal(err)
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, path), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	suiteImport, suiteSleep := "", ""
	if sleep > 0 {
		suiteImport = "\n\t\"time\""
		suiteSleep = "time.Sleep(" + strconv.FormatInt(int64(sleep), 10) + ")"
	}
	write("go.mod", "module example.com/fixture\n\ngo 1.27.5\n")
	write(filepath.Join("tests", "scenarios", "suite_test.go"), `package scenarios

import (
	"flag"
	"os"
	"testing"`+suiteImport+`
)

var report = flag.String("ginkgo.json-report", "", "")

func TestMain(m *testing.M) {
	flag.Parse()
	if *report != "" {
		_ = os.WriteFile(*report, []byte(`+"`"+`{"SuiteDescription":"fixture","SuiteSucceeded":true}`+"`"+`), 0644)
	}
	os.Exit(m.Run())
}

func TestScenario(t *testing.T) { `+suiteSleep+` }
`)
	run("add", ".")
	run("commit", "-q", "-m", "fixture")
	return dir, run("rev-parse", "HEAD")
}

type recordingStore struct {
	store.Store
	mu       sync.Mutex
	statuses []string
}

func (s *recordingStore) Put(ctx context.Context, run store.Run) error {
	s.mu.Lock()
	s.statuses = append(s.statuses, run.Status)
	s.mu.Unlock()
	return s.Store.Put(ctx, run)
}

func (s *recordingStore) recorded() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.statuses...)
}

func TestWorkspaceRunnerRunsByRef(t *testing.T) {
	repo, sha := gitSuiteFixture(t)
	fs, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st := &recordingStore{Store: fs}
	ws, err := workspace.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runner := &LocalRunner{
		Store: st, Workspace: ws, RepoURL: repo, SuitePkg: "./tests/scenarios",
		Project: "core",
	}

	run := store.Run{ID: "run-1", Status: "queued"}
	if err := runner.Start(context.Background(), run, RunRequest{Ref: sha, Mode: "real"}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	wantStatuses := []string{"validating", "provisioning", "building", "running", "collecting", "passed"}
	if got := st.recorded(); !reflect.DeepEqual(got, wantStatuses) {
		t.Errorf("persisted statuses = %v, want %v", got, wantStatuses)
	}
	stored, err := st.Get(context.Background(), "run-1")
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != "passed" || stored.SHA != sha {
		t.Errorf("run = %+v, want passed at %s", stored, sha)
	}
	if stored.Ref != sha || stored.Project != "core" || stored.Repo != workspace.NormalizeRepo(repo) {
		t.Errorf("identity = %q/%q/%q, want %q/core/%q",
			stored.Ref, stored.Project, stored.Repo, sha, workspace.NormalizeRepo(repo))
	}
	if _, err := st.GetArtifact(context.Background(), "run-1", "ginkgo.json"); err != nil {
		t.Errorf("ginkgo artifact missing: %v", err)
	}
	raw, err := st.GetArtifact(context.Background(), "run-1", "events.jsonl")
	if err != nil {
		t.Fatalf("events artifact missing: %v", err)
	}
	records, err := events.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) < 2 || records[0].Type != events.EventSuiteStart ||
		records[len(records)-1].Type != events.EventSuiteEnd {
		t.Errorf("suite boundaries missing from events: %+v", records)
	}
	templateData, err := st.GetArtifact(context.Background(), "run-1", report.TemplatesArtifact)
	if err != nil {
		t.Fatalf("templates artifact missing: %v", err)
	}
	templates, err := report.ParseTemplates(templateData)
	if err != nil || len(templates) != 0 {
		t.Errorf("templates = %v, %v (want empty scoped set)", templates, err)
	}
	timings, err := st.GetArtifact(context.Background(), "run-1", "timings.json")
	if err != nil {
		t.Fatalf("timings artifact missing: %v", err)
	}
	for _, key := range []string{
		`"validating"`, `"provisioning"`, `"building"`, `"running"`, `"collecting"`,
		`"total_ms"`, `"fetch_ms"`, `"worktree_ms"`, `"cache_hit"`,
		`"setup_ms"`, `"execute_wall_ms"`, `"events_ms"`, `"report_ms"`, `"artifacts_ms"`,
	} {
		if !strings.Contains(string(timings), key) {
			t.Errorf("timings missing %s: %s", key, timings)
		}
	}
}

func TestWorkspaceRunnerUsesCheckoutReportTemplates(t *testing.T) {
	repo, _ := gitSuiteFixture(t)
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, path), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("gokata.yml", "plugins:\n  report:\n    templates:\n      html: report.tmpl\n")
	write("report.tmpl", "checkout {{.RunID}}")
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("add", ".")
	git("commit", "-q", "-m", "templates")
	sha := git("rev-parse", "HEAD")

	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runner := &LocalRunner{Store: st, Workspace: ws, RepoURL: repo, SuitePkg: "./tests/scenarios"}
	run := store.Run{ID: "run-tpl", Status: "queued"}
	if err := runner.Start(context.Background(), run, RunRequest{Ref: sha, Mode: "real"}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	rawTemplates, err := st.GetArtifact(context.Background(), "run-tpl", report.TemplatesArtifact)
	if err != nil {
		t.Fatalf("templates artifact missing: %v", err)
	}
	templates, err := report.ParseTemplates(rawTemplates)
	if err != nil || templates["html"] != "checkout {{.RunID}}" {
		t.Fatalf("templates = %v, %v", templates, err)
	}
	srv := New(st, suite.Model{})
	rec := request(t, srv.Handler(), "GET", "/v1/runs/run-tpl/report?format=html", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "checkout run-tpl") {
		t.Errorf("workspace report = %d %q", rec.Code, rec.Body.String())
	}
}

func TestPrebuiltRunnerPersistsLifecycleAndError(t *testing.T) {
	fs, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st := &recordingStore{Store: fs}
	runner := &LocalRunner{Store: st, Binary: filepath.Join(t.TempDir(), "missing-suite")}
	run := store.Run{ID: "run-pre", Status: "queued"}
	if err := runner.Start(context.Background(), run, RunRequest{Mode: "real"}); err == nil {
		t.Fatal("missing binary should fail")
	}
	want := []string{"validating", "provisioning", "building", "running", "collecting", "error"}
	if got := st.recorded(); !reflect.DeepEqual(got, want) {
		t.Errorf("persisted statuses = %v, want %v", got, want)
	}
	stored, err := st.Get(context.Background(), "run-pre")
	if err != nil || stored.Status != "error" {
		t.Fatalf("stored run = %+v, %v", stored, err)
	}
}

func TestDevRunnerUsesLiveRepo(t *testing.T) {
	repo, sha := gitSuiteFixture(t)
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "dev-note.txt"), []byte("edit"), 0644); err != nil {
		t.Fatal(err)
	}
	runner := &LocalRunner{
		Store: st, Workspace: ws, RepoURL: repo, SuitePkg: "./tests/scenarios", Dev: true,
	}
	run := store.Run{ID: "dev-1", Status: "queued"}
	if err := runner.Start(context.Background(), run, RunRequest{Ref: sha, Mode: "scan"}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	stored, err := st.Get(context.Background(), "dev-1")
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != "passed" || stored.SHA != sha {
		t.Errorf("dev run = %+v, want passed at %s", stored, sha)
	}
}

func TestWorkspaceRunnerRunsDefaultBranch(t *testing.T) {
	repo, sha := gitSuiteFixture(t)
	cmd := exec.Command("git", "rev-parse", "--abbrev-ref", "HEAD")
	cmd.Dir = repo
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	branch := strings.TrimSpace(string(out))

	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runner := &LocalRunner{
		Store: st, Workspace: ws, RepoURL: repo, SuitePkg: "./tests/scenarios",
		Project: "core", DefaultRef: branch,
	}
	run := store.Run{ID: "default-1", Status: "queued"}
	if err := runner.Start(context.Background(), run, RunRequest{Mode: "real"}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	stored, err := st.Get(context.Background(), "default-1")
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != "passed" || stored.SHA != sha || stored.Ref != branch {
		t.Errorf("run = %+v, want passed at %s on %s", stored, sha, branch)
	}
}

func TestWorkspaceRunnerTimesOut(t *testing.T) {
	repo, sha := gitSuiteFixtureSleeping(t, 60*time.Second)
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runner := &LocalRunner{
		Store: st, Workspace: ws, RepoURL: repo, SuitePkg: "./tests/scenarios",
		Project: "core", RunTimeout: 4 * time.Second, KillGrace: 2 * time.Second,
	}
	run := store.Run{ID: "slow-1", Status: "queued"}
	start := time.Now()
	if err := runner.Start(context.Background(), run, RunRequest{Ref: sha, Mode: "real"}); err == nil {
		t.Fatal("a deadline must surface an error")
	}
	if elapsed := time.Since(start); elapsed > 45*time.Second {
		t.Errorf("timeout took %s", elapsed)
	}
	stored, err := st.Get(context.Background(), "slow-1")
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != "timed_out" {
		if raw, aerr := st.GetArtifact(context.Background(), "slow-1", "error.txt"); aerr == nil {
			t.Logf("error artifact: %s", raw)
		}
		t.Errorf("status = %q, want timed_out", stored.Status)
	}
	if _, err := st.GetArtifact(context.Background(), "slow-1", "timeout.txt"); err != nil {
		t.Errorf("timeout artifact missing: %v", err)
	}
}

func TestWorkspaceRunnerCancelIsNotTimeout(t *testing.T) {
	repo, sha := gitSuiteFixtureSleeping(t, 60*time.Second)
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runner := &LocalRunner{
		Store: st, Workspace: ws, RepoURL: repo, SuitePkg: "./tests/scenarios",
		Project: "core", KillGrace: time.Second,
	}
	run := store.Run{ID: "cancel-1", Status: "queued"}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(1500 * time.Millisecond)
		cancel()
	}()
	if err := runner.Start(ctx, run, RunRequest{Ref: sha, Mode: "real"}); err == nil {
		t.Fatal("cancellation must surface an error")
	}
	stored, err := st.Get(context.Background(), "cancel-1")
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status == "timed_out" || stored.Status == "passed" {
		t.Errorf("status = %q, want neither timed_out nor passed", stored.Status)
	}
}

func TestWorkspaceRunnerRequiresRef(t *testing.T) {
	runner := &LocalRunner{Workspace: &workspace.Workspace{}, Store: nil}
	if err := runner.ValidateRequest(RunRequest{}); err == nil {
		t.Error("workspace runner must require a ref")
	}
	if err := runner.ValidateRequest(RunRequest{Ref: "abcdef1"}); err != nil {
		t.Errorf("valid ref rejected: %v", err)
	}
}
