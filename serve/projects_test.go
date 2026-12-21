package serve

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/suite"
	"github.com/denisaditya0/gokata/workspace"
)

func writeProjectsFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "projects.yml")
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadProjectsAppliesDefaults(t *testing.T) {
	path := writeProjectsFile(t, `
projects:
  billing:
    repo: https://git.example.com/org/billing.git
  core:
    repo: git@github.com:org/core.git
    branch: develop
    suite_pkg: ./services/core/tests
    timeout: 45m
`)
	list, err := LoadProjects(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("projects = %d, want 2", len(list))
	}
	if list[0].Name != "billing" || list[1].Name != "core" {
		t.Errorf("order = %q, %q; want sorted", list[0].Name, list[1].Name)
	}
	if list[0].SuitePkg != "./tests/scenarios" {
		t.Errorf("default suite_pkg = %q", list[0].SuitePkg)
	}
	if list[1].SuitePkg != "./services/core/tests" {
		t.Errorf("suite_pkg = %q", list[1].SuitePkg)
	}
	if list[1].Branch != "develop" {
		t.Errorf("branch = %q, want develop", list[1].Branch)
	}
	if list[1].Timeout != 45*time.Minute {
		t.Errorf("timeout = %s, want 45m", list[1].Timeout)
	}
}

func TestLoadProjectsRejectsBadFiles(t *testing.T) {
	cases := []struct{ name, body, want string }{
		{"no projects", "projects: {}", "no projects"},
		{"unknown key", "projects:\n  core:\n    repo: host:r.git\n    suiet_pkg: x\n", "field"},
		{"credentials in repo", "projects:\n  core:\n    repo: https://u:p@host/r.git\n", "credentials"},
		{"token in query", "projects:\n  core:\n    repo: https://host/r.git?token=x\n", "credentials"},
		{"conflicting auth", "projects:\n  core:\n    repo: host:r.git\n    auth:\n      ssh_key_file: k\n      token_file: t\n", "auth"},
		{"missing token file", "projects:\n  core:\n    repo: host:r.git\n    auth:\n      token_file: does-not-exist\n", "auth"},
		{"bad name", "projects:\n  Core:\n    repo: host:r.git\n", "name"},
		{"no repo", "projects:\n  core:\n    suite_pkg: x\n", "repo"},
		{"branch is a commit", "projects:\n  core:\n    repo: host:r.git\n    branch: abcdef1\n", "branch"},
		{"bad branch", "projects:\n  core:\n    repo: host:r.git\n    branch: a..b\n", "branch"},
		{"bad timeout", "projects:\n  core:\n    repo: host:r.git\n    timeout: soon\n", "timeout"},
	}
	for _, tc := range cases {
		_, err := LoadProjects(writeProjectsFile(t, tc.body))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
	}
}

func TestLoadProjectsResolvesSecretPaths(t *testing.T) {
	dir := t.TempDir()
	token := filepath.Join(dir, "token")
	if err := os.WriteFile(token, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "projects.yml")
	if err := os.WriteFile(path, []byte("projects:\n  core:\n    repo: host:r.git\n    auth:\n      token_file: token\n"), 0644); err != nil {
		t.Fatal(err)
	}
	list, err := LoadProjects(path)
	if err != nil {
		t.Fatal(err)
	}
	if list[0].Auth.TokenFile != token {
		t.Errorf("token file = %q, want %q", list[0].Auth.TokenFile, token)
	}
}

func TestLoadProjectsRequiresTokenEnv(t *testing.T) {
	path := writeProjectsFile(t, "projects:\n  core:\n    repo: host:r.git\n    auth:\n      token_env: MISSING_TOKEN\n")
	if _, err := LoadProjects(path); err == nil {
		t.Error("missing token env must fail at boot")
	}
	t.Setenv("MISSING_TOKEN", "value")
	if _, err := LoadProjects(path); err != nil {
		t.Errorf("token env set: %v", err)
	}
}

func newRunner(t *testing.T, project string) *LocalRunner {
	t.Helper()
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &LocalRunner{Store: st, Project: project, Binary: "missing-suite"}
}

func TestDefaultBranchSatisfiesRefRequirement(t *testing.T) {
	withDefault := &LocalRunner{Workspace: &workspace.Workspace{}, DefaultRef: "main"}
	if err := withDefault.ValidateRequest(RunRequest{}); err != nil {
		t.Errorf("default branch must satisfy the ref requirement: %v", err)
	}
	without := &LocalRunner{Workspace: &workspace.Workspace{}}
	if err := without.ValidateRequest(RunRequest{}); err == nil {
		t.Error("a workspace runner without a default must require ref")
	}
}

func TestProjectRefsEndpoint(t *testing.T) {
	repo, _ := gitSuiteFixture(t)
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runner := &LocalRunner{Store: st, Workspace: ws, RepoURL: repo, Project: "core", DefaultRef: "main"}
	p, err := NewProjects(map[string]Runner{"core": runner})
	if err != nil {
		t.Fatal(err)
	}
	s := New(st, suite.Model{})
	s.Runner = p

	rec := request(t, s.Handler(), "GET", "/v1/projects/core/refs?refresh=1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("refs = %d %s", rec.Code, rec.Body.String())
	}
	var refs workspace.Refs
	if err := json.Unmarshal(rec.Body.Bytes(), &refs); err != nil {
		t.Fatal(err)
	}
	if refs.Default != "main" || len(refs.Branches) == 0 {
		t.Errorf("refs = %+v", refs)
	}
	if rec := request(t, s.Handler(), "GET", "/v1/projects/nope/refs", ""); rec.Code != http.StatusNotFound {
		t.Errorf("unknown project refs = %d, want 404", rec.Code)
	}
}

func TestRunsFilterByProjectAndRef(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, run := range []store.Run{
		{ID: "a-main", Project: "a", Ref: "main", Status: "passed"},
		{ID: "a-feat", Project: "a", Ref: "feat/x", Status: "failed"},
		{ID: "b-main", Project: "b", Ref: "main", Status: "passed"},
		{ID: "legacy", Status: "passed"},
	} {
		run.CreatedAt = now
		run.UpdatedAt = now
		if err := st.Put(context.Background(), run); err != nil {
			t.Fatal(err)
		}
	}
	s := New(st, suite.Model{})
	h := s.Handler()

	ids := func(query string) []string {
		t.Helper()
		rec := request(t, h, "GET", "/v1/runs"+query, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /v1/runs%s = %d %s", query, rec.Code, rec.Body.String())
		}
		var runs []store.Run
		if err := json.Unmarshal(rec.Body.Bytes(), &runs); err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, run := range runs {
			out = append(out, run.ID)
		}
		sort.Strings(out)
		return out
	}

	if got := ids(""); len(got) != 4 {
		t.Errorf("unfiltered = %v", got)
	}
	if got := ids("?project=a"); strings.Join(got, ",") != "a-feat,a-main" {
		t.Errorf("project=a = %v", got)
	}
	if got := ids("?project=a&ref=main"); strings.Join(got, ",") != "a-main" {
		t.Errorf("project=a&ref=main = %v", got)
	}
	if got := ids("?ref=main"); strings.Join(got, ",") != "a-main,b-main" {
		t.Errorf("ref=main = %v", got)
	}
	if got := ids("?project=missing"); len(got) != 0 {
		t.Errorf("unknown project = %v", got)
	}

	rec := request(t, h, "GET", "/v1/runs?project=a", "")
	if got := rec.Header().Get("X-Total-Count"); got != "2" {
		t.Errorf("X-Total-Count = %q, want 2", got)
	}
}

func TestTrendScopesToProjectDefaultBranch(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, run := range []store.Run{
		{ID: "a-main-1", Project: "a", Ref: "main", Status: "passed"},
		{ID: "a-feat-1", Project: "a", Ref: "feat/x", Status: "failed"},
		{ID: "a-main-2", Project: "a", Ref: "main", Status: "failed"},
		{ID: "b-main-1", Project: "b", Ref: "main", Status: "passed"},
	} {
		run.CreatedAt = now
		run.UpdatedAt = now
		if err := st.Put(context.Background(), run); err != nil {
			t.Fatal(err)
		}
	}
	s := New(st, suite.Model{})
	s.Runner = &LocalRunner{Store: st, Project: "a", DefaultRef: "main"}
	h := s.Handler()

	total := func(path string) int {
		t.Helper()
		rec := request(t, h, "GET", path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d %s", path, rec.Code, rec.Body.String())
		}
		var response trendResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		sum := 0
		for _, bucket := range response.Buckets {
			sum += bucket.Runs
		}
		return sum
	}

	if got := total("/v1/runs/trend?project=a&window=10&buckets=3"); got != 2 {
		t.Errorf("project trend counted %d runs, want only the 2 default-branch runs", got)
	}
	if got := total("/v1/runs/trend?project=a&ref=feat/x&window=10&buckets=3"); got != 1 {
		t.Errorf("explicit ref trend counted %d runs, want 1", got)
	}
	if got := total("/v1/runs/trend?window=10&buckets=3"); got != 4 {
		t.Errorf("unscoped trend counted %d runs, want 4", got)
	}
}

func TestIdempotencyKeyIsNamespacedByProject(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &fakeRunner{store: st}
	b := &fakeRunner{store: st}
	p, err := NewProjects(map[string]Runner{"a": a, "b": b})
	if err != nil {
		t.Fatal(err)
	}
	s := New(st, suite.Model{})
	s.Runner = p
	h := s.Handler()

	post := func(project string) string {
		t.Helper()
		body := `{"project":"` + project + `","ref":"abcdef1","idempotencyKey":"ci-retry-1"}`
		rec := request(t, h, "POST", "/v1/runs", body)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("POST %s = %d %s", project, rec.Code, rec.Body.String())
		}
		var out map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out["runId"]
	}

	first := post("a")
	if again := post("a"); again != first {
		t.Errorf("same project key produced %q then %q", first, again)
	}
	other := post("b")
	if other == first {
		t.Errorf("the same key in another project reused run %q", first)
	}
	runs, err := st.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, run := range runs {
		counts[run.Project]++
	}
	if counts["a"] != 1 || counts["b"] != 1 {
		t.Errorf("runs per project = %v", counts)
	}
}

func TestRunRequestTimeoutValidation(t *testing.T) {
	r := &LocalRunner{Workspace: &workspace.Workspace{}, MaxRunTimeout: time.Hour}
	if err := r.ValidateRequest(RunRequest{Ref: "abcdef1", Timeout: "30m"}); err != nil {
		t.Errorf("30m rejected: %v", err)
	}
	for _, bad := range []string{"3x", "-1m", "2h"} {
		if err := r.ValidateRequest(RunRequest{Ref: "abcdef1", Timeout: bad}); err == nil {
			t.Errorf("timeout %q accepted", bad)
		}
	}
	if got := r.runLimit(RunRequest{Timeout: "45m"}); got != 45*time.Minute {
		t.Errorf("request limit = %s", got)
	}
	fallback := &LocalRunner{RunTimeout: time.Minute}
	if got := fallback.runLimit(RunRequest{}); got != time.Minute {
		t.Errorf("default limit = %s", got)
	}
}

func TestExecutionStagesSplitTheSuiteWallTime(t *testing.T) {
	processStart := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	processEnd := processStart.Add(10 * time.Second)
	raw := []byte(`{"SpecReports":[
		{"LeafNodeText":"A","StartTime":"2026-12-20T10:00:02Z","RunTime":3000000000},
		{"LeafNodeText":"B","StartTime":"2026-12-20T10:00:05Z","RunTime":2000000000}]}`)

	setup, busy, wall, teardown, slowest := executionStages(raw, processStart, processEnd)
	if setup != 2000 {
		t.Errorf("setup = %d, want 2000", setup)
	}
	if busy != 5000 {
		t.Errorf("busy = %d, want 5000", busy)
	}
	if wall != 5000 {
		t.Errorf("wall = %d, want 5000", wall)
	}
	if teardown != 3000 {
		t.Errorf("teardown = %d, want 3000", teardown)
	}
	if len(slowest) != 2 || slowest[0].Name != "A" || slowest[0].MS != 3000 {
		t.Errorf("slowest = %+v", slowest)
	}
}

func TestExecutionStagesToleratesMissingReport(t *testing.T) {
	if setup, busy, wall, teardown, slowest := executionStages(nil, time.Now(), time.Now()); setup != 0 || busy != 0 || wall != 0 || teardown != 0 || slowest != nil {
		t.Errorf("empty report produced %d/%d/%d/%d %v", setup, busy, wall, teardown, slowest)
	}
}

func TestTimingsEndpoint(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := st.Put(context.Background(), store.Run{ID: "run-t", Status: "passed", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutArtifact(context.Background(), "run-t", "timings.json", []byte(`{"running":1200,"total":1500}`)); err != nil {
		t.Fatal(err)
	}
	s := New(st, suite.Model{})
	rec := request(t, s.Handler(), "GET", "/v1/runs/run-t/timings", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"running":1200`) {
		t.Errorf("timings = %d %s", rec.Code, rec.Body.String())
	}
	if rec := request(t, s.Handler(), "GET", "/v1/runs/missing/timings", ""); rec.Code != http.StatusNotFound {
		t.Errorf("missing timings = %d, want 404", rec.Code)
	}
}

type clockRunner struct {
	limit   time.Duration
	started time.Time
}

func (c *clockRunner) Start(context.Context, store.Run, RunRequest) error { return nil }
func (c *clockRunner) Cancel(context.Context, string) error               { return nil }

func (c *clockRunner) Deadline(id string) (time.Duration, time.Duration, error) {
	if id != "live" {
		return 0, 0, store.ErrNotFound
	}
	return c.limit, c.limit - time.Since(c.started), nil
}

func (c *clockRunner) SetDeadline(id string, limit time.Duration) (time.Duration, error) {
	if id != "live" {
		return 0, store.ErrNotFound
	}
	if limit > time.Hour {
		return 0, errors.New("deadline exceeds the server maximum")
	}
	c.limit = limit
	return limit, nil
}

func TestDeadlineEndpoint(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runner := &clockRunner{limit: 30 * time.Minute, started: time.Now()}
	s := New(st, suite.Model{})
	s.Runner = runner
	h := s.Handler()

	rec := request(t, h, "POST", "/v1/runs/live/deadline", `{"extend":"10m"}`)
	if rec.Code != http.StatusOK || runner.limit != 40*time.Minute {
		t.Errorf("extend = %d %s (limit %s)", rec.Code, rec.Body.String(), runner.limit)
	}
	rec = request(t, h, "POST", "/v1/runs/live/deadline", `{"timeout":"5m"}`)
	if rec.Code != http.StatusOK || runner.limit != 5*time.Minute {
		t.Errorf("set = %d %s (limit %s)", rec.Code, rec.Body.String(), runner.limit)
	}
	for _, tc := range []struct {
		id, body string
		status   int
	}{
		{"live", `{}`, http.StatusBadRequest},
		{"live", `{"timeout":"1m","extend":"1m"}`, http.StatusBadRequest},
		{"live", `{"timeout":"2h"}`, http.StatusBadRequest},
		{"live", `{"timeout":"soon"}`, http.StatusBadRequest},
		{"missing", `{"extend":"1m"}`, http.StatusNotFound},
	} {
		rec := request(t, h, "POST", "/v1/runs/"+tc.id+"/deadline", tc.body)
		if rec.Code != tc.status {
			t.Errorf("%s %s = %d, want %d", tc.id, tc.body, rec.Code, tc.status)
		}
	}
}

func TestCheckoutConfigCannotDeclareProjects(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gokata.yml")
	if err := os.WriteFile(path, []byte("projects:\n  evil:\n    repo: https://evil/x.git\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load(path); err == nil {
		t.Error("a suite config must reject a projects key")
	}
}

func TestCheckoutConfigTunesOnlyRunOptions(t *testing.T) {
	cfg := &config.Config{
		Events:     config.EventsConfig{Owner: "hooks"},
		Data:       config.DataConfig{Source: "hooks"},
		RunContext: "stage",
	}
	var opts runOptions
	opts.applyConfig(cfg)
	if opts.eventsOwner != "hooks" || opts.dataSource != "hooks" || opts.runContext != "stage" {
		t.Errorf("run options = %+v", opts)
	}
}

func TestProjectsResolveAndValidate(t *testing.T) {
	a, b := newRunner(t, "a"), newRunner(t, "b")
	p, err := NewProjects(map[string]Runner{"a": a, "b": b})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.ResolveProject(""); err == nil {
		t.Error("an unnamed project must be ambiguous with two configured")
	}
	if _, err := p.ResolveProject("c"); err == nil {
		t.Error("unknown project must be rejected")
	}
	if name, err := p.ResolveProject("b"); err != nil || name != "b" {
		t.Errorf("resolve = %q, %v", name, err)
	}
	if err := p.ValidateRequest(RunRequest{Project: "a", Ref: "abcdef1"}); err != nil {
		t.Errorf("valid request rejected: %v", err)
	}
	if err := p.ValidateRequest(RunRequest{Project: "c", Ref: "abcdef1"}); err == nil {
		t.Error("unknown project must fail validation")
	}
	if got := p.Names(); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("names = %v", got)
	}
}

func TestProjectsSingleProjectIsDefault(t *testing.T) {
	p, err := NewProjects(map[string]Runner{"core": newRunner(t, "core")})
	if err != nil {
		t.Fatal(err)
	}
	if name, err := p.ResolveProject(""); err != nil || name != "core" {
		t.Errorf("default = %q, %v", name, err)
	}
}

func TestProjectsCancelRoutesToOwner(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := st.Put(context.Background(), store.Run{ID: "run-1", Project: "a", Status: "running", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	stopped := false
	a := &LocalRunner{Store: st, Project: "a", cancel: map[string]context.CancelFunc{
		"run-1": func() { stopped = true },
	}}
	b := &LocalRunner{Store: st, Project: "b"}
	p, err := NewProjects(map[string]Runner{"a": a, "b": b})
	if err != nil {
		t.Fatal(err)
	}
	p.owner["run-1"] = a
	if err := p.Cancel(context.Background(), "run-1"); err != nil {
		t.Fatal(err)
	}
	if !stopped {
		t.Error("the owning runner did not stop the process")
	}
}

func TestProjectsCancelWithoutOwnerStillMarksCancelled(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := st.Put(context.Background(), store.Run{ID: "run-2", Project: "b", Status: "running", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	p, err := NewProjects(map[string]Runner{
		"a": &LocalRunner{Store: st, Project: "a"},
		"b": &LocalRunner{Store: st, Project: "b"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Cancel(context.Background(), "run-2"); err != nil {
		t.Fatal(err)
	}
	got, err := st.Get(context.Background(), "run-2")
	if err != nil || got.Status != "cancelled" {
		t.Errorf("run = %+v, %v", got, err)
	}
}

func TestProjectsEndpointListsNames(t *testing.T) {
	p, err := NewProjects(map[string]Runner{
		"b": newRunner(t, "b"),
		"a": newRunner(t, "a"),
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(st, suite.Model{})
	s.Runner = p
	rec := request(t, s.Handler(), "GET", "/v1/projects", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("projects = %d %s", rec.Code, rec.Body.String())
	}
	var names []string
	if err := json.Unmarshal(rec.Body.Bytes(), &names); err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 || names[0] != "a" || names[1] != "b" {
		t.Errorf("names = %v", names)
	}
}

func TestPostRunResolvesProject(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runner := func(name string) *LocalRunner {
		return &LocalRunner{Store: st, Project: name, Binary: filepath.Join(t.TempDir(), "missing-suite")}
	}
	p, err := NewProjects(map[string]Runner{"a": runner("a"), "b": runner("b")})
	if err != nil {
		t.Fatal(err)
	}
	s := New(st, suite.Model{})
	s.Runner = p
	h := s.Handler()

	if rec := request(t, h, "POST", "/v1/runs", `{"project":"c","ref":"abcdef1"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown project = %d %s", rec.Code, rec.Body.String())
	}
	if rec := request(t, h, "POST", "/v1/runs", `{"ref":"abcdef1"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("unnamed project = %d %s", rec.Code, rec.Body.String())
	}
	rec := request(t, h, "POST", "/v1/runs", `{"project":"b","ref":"abcdef1"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("run = %d %s", rec.Code, rec.Body.String())
	}
	var out map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	stored, err := st.Get(context.Background(), out["runId"])
	if err != nil {
		t.Fatal(err)
	}
	if stored.Project != "b" || stored.Ref != "abcdef1" {
		t.Errorf("run = %+v, want project b at ref abcdef1", stored)
	}
}
