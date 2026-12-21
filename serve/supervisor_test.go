package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/suite"
)

// blockingRunner lets a test hold a run inside Start and observe scheduling.
type blockingRunner struct {
	store store.Store

	mu     sync.Mutex
	starts int
	gate   chan struct{}
}

func (b *blockingRunner) Start(ctx context.Context, run store.Run, req RunRequest) error {
	b.mu.Lock()
	b.starts++
	b.mu.Unlock()
	select {
	case <-b.gate:
	case <-ctx.Done():
		return ctx.Err()
	}
	run.Status = "passed"
	run.UpdatedAt = time.Now().UTC()
	return b.store.Put(ctx, run)
}

func (b *blockingRunner) Cancel(ctx context.Context, id string) error {
	run, err := b.store.Get(ctx, id)
	if err != nil {
		return err
	}
	if terminal(run.Status) {
		return nil
	}
	run.Status = "cancelled"
	run.UpdatedAt = time.Now().UTC()
	return b.store.Put(ctx, run)
}

func (b *blockingRunner) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.starts
}

func waitFor(t *testing.T, what string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func newSupervisorFixture(t *testing.T, runners map[string]*blockingRunner, slots int, caps map[string]int) (*Supervisor, store.Store) {
	t.Helper()
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]Runner, len(runners))
	for name, runner := range runners {
		runner.store = st
		byName[name] = runner
	}
	projects, err := NewProjects(byName)
	if err != nil {
		t.Fatal(err)
	}
	return NewSupervisor(projects, st, slots, caps), st
}

func queuedRun(t *testing.T, st store.Store, id, project string) store.Run {
	t.Helper()
	now := time.Now().UTC()
	run := store.Run{ID: id, Project: project, Ref: "abcdef1", Status: "queued", CreatedAt: now, UpdatedAt: now}
	if err := st.Put(context.Background(), run); err != nil {
		t.Fatal(err)
	}
	return run
}

func TestSupervisorStartDoesNotBlock(t *testing.T) {
	runner := &blockingRunner{gate: make(chan struct{})}
	sup, st := newSupervisorFixture(t, map[string]*blockingRunner{"core": runner}, 1, nil)
	defer sup.Close(context.Background())
	run := queuedRun(t, st, "run-a", "core")

	start := time.Now()
	if err := sup.Start(context.Background(), run, RunRequest{Project: run.Project, Ref: "abcdef1"}); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Errorf("Start blocked for %s", elapsed)
	}
	waitFor(t, "the worker to start", func() bool { return runner.count() == 1 })
	stored, err := st.Get(context.Background(), "run-a")
	if err != nil || stored.Status != "queued" {
		t.Errorf("status = %q, %v; want queued while the runner holds", stored.Status, err)
	}
	runner.gate <- struct{}{}
	waitFor(t, "the run to finish", func() bool {
		current, err := st.Get(context.Background(), "run-a")
		return err == nil && current.Status == "passed"
	})
}

func TestSupervisorHonoursProjectCap(t *testing.T) {
	a := &blockingRunner{gate: make(chan struct{}, 4)}
	b := &blockingRunner{gate: make(chan struct{}, 4)}
	sup, st := newSupervisorFixture(t, map[string]*blockingRunner{"a": a, "b": b}, 2, map[string]int{"a": 1})
	defer sup.Close(context.Background())

	for _, id := range []string{"a-1", "a-2"} {
		run := queuedRun(t, st, id, "a")
		if err := sup.Start(context.Background(), run, RunRequest{Project: run.Project, Ref: "abcdef1"}); err != nil {
			t.Fatal(err)
		}
	}
	runB := queuedRun(t, st, "b-1", "b")
	if err := sup.Start(context.Background(), runB, RunRequest{Project: "b", Ref: "abcdef1"}); err != nil {
		t.Fatal(err)
	}

	waitFor(t, "both projects to start one run", func() bool { return a.count() == 1 && b.count() == 1 })
	time.Sleep(100 * time.Millisecond)
	if a.count() != 1 {
		t.Errorf("project a started %d runs despite cap 1", a.count())
	}

	a.gate <- struct{}{}
	waitFor(t, "the second a run to start", func() bool { return a.count() == 2 })
	b.gate <- struct{}{}
	a.gate <- struct{}{}
	a.gate <- struct{}{}
}

func TestSupervisorSkipsCancelledQueuedRun(t *testing.T) {
	runner := &blockingRunner{gate: make(chan struct{}, 1)}
	sup, st := newSupervisorFixture(t, map[string]*blockingRunner{"core": runner}, 1, nil)
	defer sup.Close(context.Background())

	run := queuedRun(t, st, "run-c", "core")
	run.Status = "cancelled"
	if err := st.Put(context.Background(), run); err != nil {
		t.Fatal(err)
	}
	if err := sup.Start(context.Background(), run, RunRequest{Project: run.Project, Ref: "abcdef1"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if runner.count() != 0 {
		t.Errorf("a cancelled run reached the runner")
	}
}

type panicRunner struct{ store store.Store }

func (p *panicRunner) Start(context.Context, store.Run, RunRequest) error { panic("boom") }
func (p *panicRunner) Cancel(context.Context, string) error               { return nil }

func TestSupervisorRecoversPanic(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	projects, err := NewProjects(map[string]Runner{"core": &panicRunner{store: st}})
	if err != nil {
		t.Fatal(err)
	}
	sup := NewSupervisor(projects, st, 1, nil)
	defer sup.Close(context.Background())

	run := queuedRun(t, st, "run-p", "core")
	if err := sup.Start(context.Background(), run, RunRequest{Project: run.Project, Ref: "abcdef1"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the panic to be recorded", func() bool {
		current, err := st.Get(context.Background(), "run-p")
		return err == nil && current.Status == "error"
	})
	if _, err := st.GetArtifact(context.Background(), "run-p", "panic.txt"); err != nil {
		t.Errorf("panic artifact missing: %v", err)
	}
}

func TestSupervisorQueueSnapshot(t *testing.T) {
	runner := &blockingRunner{gate: make(chan struct{}, 1)}
	sup, st := newSupervisorFixture(t, map[string]*blockingRunner{"core": runner}, 1, nil)
	defer sup.Close(context.Background())

	for _, id := range []string{"run-1", "run-2"} {
		run := queuedRun(t, st, id, "core")
		if err := sup.Start(context.Background(), run, RunRequest{Project: run.Project, Ref: "abcdef1"}); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, "the first run to start", func() bool { return runner.count() == 1 })
	snapshot := sup.Queue()
	if snapshot.Running != 1 || snapshot.Waiting != 1 || len(snapshot.Live) != 1 {
		t.Errorf("queue = %+v", snapshot)
	}
	if snapshot.Live[0].Project != "core" || snapshot.Live[0].RunID == "" {
		t.Errorf("live = %+v", snapshot.Live[0])
	}
	runner.gate <- struct{}{}
	waitFor(t, "the second run to start", func() bool { return runner.count() == 2 })
	runner.gate <- struct{}{}
}

func TestSupervisorCloseCancelsLiveRuns(t *testing.T) {
	runner := &blockingRunner{gate: make(chan struct{})}
	sup, st := newSupervisorFixture(t, map[string]*blockingRunner{"core": runner}, 1, nil)
	run := queuedRun(t, st, "run-s", "core")
	if err := sup.Start(context.Background(), run, RunRequest{Project: run.Project, Ref: "abcdef1"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the run to start", func() bool { return runner.count() == 1 })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := sup.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	stored, err := st.Get(context.Background(), "run-s")
	if err != nil || stored.Status != "cancelled" {
		t.Errorf("status = %q, %v; want cancelled", stored.Status, err)
	}
}

func TestSupervisorCloseCancelsQueuedRunsToo(t *testing.T) {
	runner := &blockingRunner{gate: make(chan struct{})}
	sup, st := newSupervisorFixture(t, map[string]*blockingRunner{"core": runner}, 1, nil)
	for _, id := range []string{"run-live", "run-waiting"} {
		run := queuedRun(t, st, id, "core")
		if err := sup.Start(context.Background(), run, RunRequest{Project: "core", Ref: "abcdef1"}); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, "the first run to start", func() bool { return runner.count() == 1 })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := sup.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	for _, id := range []string{"run-live", "run-waiting"} {
		stored, err := st.Get(context.Background(), id)
		if err != nil || stored.Status != "cancelled" {
			t.Errorf("%s = %q, %v; want cancelled", id, stored.Status, err)
		}
	}
}

func TestRecoverRunsMarksInterrupted(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, run := range []store.Run{
		{ID: "run-running", Status: "running", CreatedAt: now, UpdatedAt: now},
		{ID: "run-queued", Status: "queued", CreatedAt: now, UpdatedAt: now},
		{ID: "run-done", Status: "passed", CreatedAt: now, UpdatedAt: now},
	} {
		if err := st.Put(context.Background(), run); err != nil {
			t.Fatal(err)
		}
	}
	recovered, err := RecoverRuns(context.Background(), st)
	if err != nil || recovered != 2 {
		t.Fatalf("recovered = %d, %v", recovered, err)
	}
	for _, id := range []string{"run-running", "run-queued"} {
		run, err := st.Get(context.Background(), id)
		if err != nil || run.Status != "error" {
			t.Errorf("%s = %+v, %v", id, run, err)
		}
		if _, err := st.GetArtifact(context.Background(), id, "interrupted.txt"); err != nil {
			t.Errorf("%s missing interrupted.txt: %v", id, err)
		}
	}
	done, err := st.Get(context.Background(), "run-done")
	if err != nil || done.Status != "passed" {
		t.Errorf("terminal run changed: %+v, %v", done, err)
	}
}

func TestPostRunReturnsBeforeCompletion(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runner := &blockingRunner{gate: make(chan struct{}), store: st}
	projects, err := NewProjects(map[string]Runner{"core": runner})
	if err != nil {
		t.Fatal(err)
	}
	sup := NewSupervisor(projects, st, 1, nil)
	defer sup.Close(context.Background())

	s := New(st, suite.Model{})
	s.Runner = sup
	rec := request(t, s.Handler(), "POST", "/v1/runs", `{"project":"core","ref":"abcdef1"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body.String())
	}
	var out map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the run to start", func() bool { return runner.count() == 1 })
	stored, err := st.Get(context.Background(), out["runId"])
	if err != nil || stored.Status != "queued" {
		t.Errorf("status = %q, %v; the trigger must return before the run finishes", stored.Status, err)
	}
	runner.gate <- struct{}{}
	waitFor(t, "the run to finish", func() bool {
		current, err := st.Get(context.Background(), out["runId"])
		return err == nil && current.Status == "passed"
	})
}

func TestMetricsExposeRunsAndQueue(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := st.Put(context.Background(), store.Run{ID: "run-m", Project: "core", Status: "passed", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	runner := &blockingRunner{gate: make(chan struct{}, 1), store: st}
	projects, err := NewProjects(map[string]Runner{"core": runner})
	if err != nil {
		t.Fatal(err)
	}
	sup := NewSupervisor(projects, st, 2, nil)
	defer sup.Close(context.Background())

	s := New(st, suite.Model{})
	s.Runner = sup
	rec := request(t, s.Handler(), "GET", "/metrics", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/plain") {
		t.Errorf("content type = %q", ct)
	}
	for _, want := range []string{
		"gokata_up 1",
		`gokata_runs{project="core",status="passed"} 1`,
		"gokata_queue_slots 2",
		"gokata_queue_running 0",
		"gokata_queue_waiting 0",
	} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("metrics missing %q:\n%s", want, rec.Body.String())
		}
	}
}

func TestReadyzReportsDraining(t *testing.T) {
	runner := &blockingRunner{gate: make(chan struct{}, 1)}
	sup, st := newSupervisorFixture(t, map[string]*blockingRunner{"core": runner}, 1, nil)
	s := New(st, suite.Model{})
	s.Runner = sup
	h := s.Handler()

	rec := request(t, h, "GET", "/readyz", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ok") {
		t.Errorf("readyz = %d %q", rec.Code, rec.Body.String())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = sup.Close(ctx)
	rec = request(t, h, "GET", "/readyz", "")
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "draining") {
		t.Errorf("draining readyz = %d %q", rec.Code, rec.Body.String())
	}
}

func TestSupervisorReadiness(t *testing.T) {
	sup, _ := newSupervisorFixture(t, map[string]*blockingRunner{"core": {gate: make(chan struct{})}}, 1, nil)
	if !sup.Healthy() {
		t.Error("a fresh supervisor is not healthy")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = sup.Close(ctx)
	if sup.Healthy() {
		t.Error("a closed supervisor reports healthy")
	}
}
