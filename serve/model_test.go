package serve

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/suite"
	"github.com/denisaditya0/gokata/workspace"
)

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// scenarioRepoFixture builds a YAML-authored suite repository.
func scenarioRepoFixture(t *testing.T) (repo, branch string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q")
	gitRun(t, dir, "config", "user.email", "test@example.com")
	gitRun(t, dir, "config", "user.name", "test")
	writeScenarios(t, dir, "demo.yml", `
scenarios:
  - scenario: Get post
    service: demo
    steps:
      - {endpoint: get-post, service: demo, condition: success}
`)
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "fixture")
	return dir, gitRun(t, dir, "rev-parse", "--abbrev-ref", "HEAD")
}

func writeScenarios(t *testing.T, repo, name, body string) {
	t.Helper()
	dir := filepath.Join(repo, "scenarios")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestProjectModelLoadsFromBranchAndReloadsOnAdvance(t *testing.T) {
	repo, branch := scenarioRepoFixture(t)
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runner := &LocalRunner{Store: st, Workspace: ws, RepoURL: repo, Project: "core", DefaultRef: branch}

	model, err := runner.Model(context.Background(), "core")
	if err != nil {
		t.Fatal(err)
	}
	if len(model.Scenarios) != 1 || model.Scenarios[0].Name != "Get post" {
		t.Errorf("model = %+v", model.Scenarios)
	}

	writeScenarios(t, repo, "demo.yml", `
scenarios:
  - scenario: Get post
    service: demo
    steps:
      - {endpoint: get-post, service: demo, condition: success}
  - scenario: Get missing post
    service: demo
    steps:
      - {endpoint: get-post, service: demo, condition: not-found}
`)
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-q", "-m", "second")
	model, err = runner.Model(context.Background(), "core")
	if err != nil {
		t.Fatal(err)
	}
	if len(model.Scenarios) != 2 {
		t.Errorf("reloaded model = %d scenarios, want 2", len(model.Scenarios))
	}

	if _, err := runner.Model(context.Background(), "other"); !errors.Is(err, ErrUnknownProject) {
		t.Errorf("unknown project error = %v", err)
	}
}

func TestModelIgnoresUnrelatedTLSConfig(t *testing.T) {
	repo, branch := scenarioRepoFixture(t)
	if err := os.WriteFile(filepath.Join(repo, "gokata.yml"), []byte("authoring:\n  source: yaml\ntls:\n  ca_file: /definitely/missing.pem\n"), 0644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-q", "-m", "tls config")
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runner := &LocalRunner{Store: st, Workspace: ws, RepoURL: repo, Project: "core", DefaultRef: branch}
	model, err := runner.Model(context.Background(), "core")
	if err != nil {
		t.Fatalf("a model must not depend on TLS files: %v", err)
	}
	if len(model.Scenarios) != 1 {
		t.Errorf("scenarios = %d", len(model.Scenarios))
	}
}

func TestModelRefreshSkipsGit(t *testing.T) {
	repo, branch := scenarioRepoFixture(t)
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runner := &LocalRunner{
		Store: st, Workspace: ws, RepoURL: repo, Project: "core",
		DefaultRef: branch, ModelRefresh: time.Minute,
	}
	if _, err := runner.Model(context.Background(), "core"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(repo, repo+"-gone"); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Model(context.Background(), "core"); err != nil {
		t.Fatalf("cached model touched git: %v", err)
	}
	runner.ModelRefresh = 0
	if _, err := runner.Model(context.Background(), "core"); err == nil {
		t.Error("an unrefreshed model must reload and fail")
	}
}

func TestDirWithinCaps(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.yml", "b.yml", "c.yml"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("0123456789"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := dirWithin(dir, 2, 1<<20); err == nil {
		t.Error("file count cap not enforced")
	}
	if err := dirWithin(dir, 10, 15); err == nil {
		t.Error("byte cap not enforced")
	}
	if err := dirWithin(dir, 10, 1<<20); err != nil {
		t.Errorf("within caps rejected: %v", err)
	}
	if err := dirWithin(filepath.Join(dir, "missing"), 1, 1); err != nil {
		t.Errorf("missing dir rejected: %v", err)
	}
}

func TestRepoModeServesLocalModel(t *testing.T) {
	ws, err := workspace.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	local := suite.Model{SuiteVersion: suite.ModelVersion, Scenarios: []suite.Scenario{{Name: "Local"}}}
	runner := &LocalRunner{Workspace: ws, RepoURL: "local", Project: "default", LocalModel: local}
	got, err := runner.Model(context.Background(), "default")
	if err != nil {
		t.Fatalf("fallback model: %v", err)
	}
	if len(got.Scenarios) != 1 || got.Scenarios[0].Name != "Local" {
		t.Errorf("model = %+v", got.Scenarios)
	}
}

func TestProjectModelNeedsBranch(t *testing.T) {
	repo, _ := scenarioRepoFixture(t)
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runner := &LocalRunner{Store: st, Workspace: ws, RepoURL: repo, Project: "core"}
	if _, err := runner.Model(context.Background(), "core"); err == nil {
		t.Error("a project without branch must not load a model")
	}
}

func TestSuiteEndpointServesProjectModel(t *testing.T) {
	repo, branch := scenarioRepoFixture(t)
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runner := &LocalRunner{
		Store: st, Workspace: ws, RepoURL: repo, Project: "core", DefaultRef: branch,
	}
	projects, err := NewProjects(map[string]Runner{"core": runner})
	if err != nil {
		t.Fatal(err)
	}
	sup := NewSupervisor(projects, st, 1, nil)
	defer sup.Close(context.Background())
	s := New(st, suite.Model{})
	s.Runner = sup
	h := s.Handler()

	rec := request(t, h, "GET", "/v1/suite?project=core", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Get post") {
		t.Errorf("suite = %d %s", rec.Code, rec.Body.String())
	}
	if rec := request(t, h, "GET", "/v1/suite?project=missing", ""); rec.Code != http.StatusNotFound {
		t.Errorf("unknown project = %d, want 404", rec.Code)
	}
}
