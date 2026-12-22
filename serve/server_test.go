package serve

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/suite"
)

type fakeRunner struct {
	store   store.Store
	starts  int
	cancels []string
	lastReq RunRequest
}

func (f *fakeRunner) Start(ctx context.Context, run store.Run, req RunRequest) error {
	f.starts++
	f.lastReq = req
	run.Status = "passed"
	run.UpdatedAt = time.Now().UTC()
	return f.store.Put(ctx, run)
}

func (f *fakeRunner) Cancel(ctx context.Context, id string) error {
	f.cancels = append(f.cancels, id)
	run, err := f.store.Get(ctx, id)
	if err != nil {
		return err
	}
	run.Status = "cancelled"
	return f.store.Put(ctx, run)
}

func testServer(t *testing.T) (*Server, *fakeRunner) {
	t.Helper()
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	model := suite.Model{
		SuiteVersion: suite.ModelVersion,
		Keywords:     []suite.Keyword{{Service: "auth", Endpoint: "login", Conditions: []string{"success"}}},
		Scenarios:    []suite.Scenario{{Name: "Login", Service: "auth"}},
	}
	s := New(st, model)
	runner := &fakeRunner{store: st}
	s.Runner = runner
	return s, runner
}

func request(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRunRequestValidatesProcs(t *testing.T) {
	for _, req := range []RunRequest{{Procs: 0}, {Procs: 1}, {Procs: 4}} {
		if err := validateRunRequest(req); err != nil {
			t.Errorf("procs=%d should be accepted: %v", req.Procs, err)
		}
	}
	if err := validateRunRequest(RunRequest{Procs: -1}); err == nil {
		t.Error("negative procs must be rejected")
	}

	s, runner := testServer(t)
	s.MaxProcs = 2
	rec := request(t, s.Handler(), "POST", "/v1/runs", `{"procs":8}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST procs=8 = %d %s", rec.Code, rec.Body.String())
	}
	if runner.lastReq.Procs != 2 {
		t.Errorf("runner procs = %d, want the server cap 2", runner.lastReq.Procs)
	}
}

func TestRunRequestValidatesSeedAndFlakeAttempts(t *testing.T) {
	for _, req := range []RunRequest{{Seed: -1}, {FlakeAttempts: -1}} {
		if err := validateRunRequest(req); err == nil {
			t.Errorf("invalid request accepted: %+v", req)
		}
	}
	if err := validateRunRequest(RunRequest{Seed: 42, FlakeAttempts: 3}); err != nil {
		t.Errorf("valid seed/flake request rejected: %v", err)
	}
}

func TestPostRunStoresSeedAndPassesFlakeAttempts(t *testing.T) {
	s, runner := testServer(t)
	rec := request(t, s.Handler(), "POST", "/v1/runs", `{"mode":"real","seed":12345,"flakeAttempts":4}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST run = %d %s", rec.Code, rec.Body.String())
	}
	var out map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	run, err := s.Store.Get(context.Background(), out["runId"])
	if err != nil || run.Seed != 12345 {
		t.Errorf("stored run = %+v, %v", run, err)
	}
	if runner.lastReq.Seed != 12345 || runner.lastReq.FlakeAttempts != 4 {
		t.Errorf("runner request = %+v", runner.lastReq)
	}
}

func TestJourneyEndpoint(t *testing.T) {
	s, _ := testServer(t)
	rec := request(t, s.Handler(), "GET", "/v1/suite/journey", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Login") {
		t.Fatalf("journey = %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Errorf("content type = %q", rec.Header().Get("Content-Type"))
	}
}

func TestRunEndpointsRedactLabels(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run := store.Run{
		ID: "run-1", Status: "passed", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		Labels: map[string][]string{"token": {"abc123"}},
	}
	if err := st.Put(context.Background(), run); err != nil {
		t.Fatal(err)
	}
	s := New(st, suite.Model{})
	for _, path := range []string{"/v1/runs", "/v1/runs/run-1"} {
		rec := request(t, s.Handler(), "GET", path, "")
		body := rec.Body.String()
		if rec.Code != http.StatusOK || strings.Contains(body, "abc123") || !strings.Contains(body, "***") {
			t.Errorf("%s must redact labels: %d %s", path, rec.Code, body)
		}
	}
}

func TestKeywordsEndpointRedactsSecrets(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	model := suite.Model{
		SuiteVersion: suite.ModelVersion,
		Keywords: []suite.Keyword{{
			Service: "auth", Endpoint: "login",
			Branches: []suite.Branch{{Condition: "success", Asserts: []suite.Assert{{
				Kind: "field", Path: "body", Expected: map[string]any{"token": "abc123"},
			}}}},
		}},
	}
	rec := request(t, New(st, model).Handler(), "GET", "/v1/suite/keywords", "")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || strings.Contains(body, "abc123") || !strings.Contains(body, "***") {
		t.Errorf("keywords must be redacted: %d %s", rec.Code, body)
	}
}

func TestJourneyEndpointRedactsSecrets(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	model := suite.Model{
		SuiteVersion: suite.ModelVersion,
		Keywords: []suite.Keyword{{
			Service: "auth", Endpoint: "login",
			Branches: []suite.Branch{{Condition: "success", Asserts: []suite.Assert{{
				Kind: "field", Path: "body", Expected: map[string]any{"token": "abc123"},
			}}}},
		}},
		Scenarios: []suite.Scenario{{
			Name: "Login", Service: "auth",
			Steps: []suite.Step{{Endpoint: "login", Service: "auth", Condition: "success"}},
		}},
	}
	rec := request(t, New(st, model).Handler(), "GET", "/v1/suite/journey", "")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || strings.Contains(body, "abc123") || !strings.Contains(body, "***") {
		t.Errorf("journey must be redacted: %d %s", rec.Code, body)
	}
}

func TestSuiteEndpoints(t *testing.T) {
	s, _ := testServer(t)
	h := s.Handler()

	rec := request(t, h, "GET", "/v1/suite", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"suiteVersion"`) {
		t.Fatalf("suite = %d %s", rec.Code, rec.Body.String())
	}
	rec = request(t, h, "GET", "/v1/suite/keywords", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"login"`) {
		t.Fatalf("keywords = %d %s", rec.Code, rec.Body.String())
	}
	rec = request(t, h, "GET", "/v1/suite/mindmap", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "mindmap") {
		t.Fatalf("mindmap = %d %s", rec.Code, rec.Body.String())
	}
}

func TestRunsAreIdempotent(t *testing.T) {
	s, runner := testServer(t)
	h := s.Handler()
	body := `{"ref":"abc1234","mode":"real","idempotencyKey":"ci-retry-1"}`

	first := request(t, h, "POST", "/v1/runs", body)
	if first.Code != http.StatusAccepted {
		t.Fatalf("first = %d %s", first.Code, first.Body.String())
	}
	var out map[string]string
	if err := json.Unmarshal(first.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	id := out["runId"]
	if id == "" {
		t.Fatal("no runId")
	}
	second := request(t, h, "POST", "/v1/runs", body)
	if second.Code != http.StatusAccepted || !strings.Contains(second.Body.String(), id) {
		t.Fatalf("second = %d %s", second.Code, second.Body.String())
	}
	if runner.starts != 1 {
		t.Errorf("runner started %d times, want 1", runner.starts)
	}

	rec := request(t, h, "GET", "/v1/runs", "")
	if rec.Code != 200 || strings.Count(rec.Body.String(), id) != 1 {
		t.Errorf("list = %d %s", rec.Code, rec.Body.String())
	}
	var listed []store.Run
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 {
		t.Errorf("idempotent retry left %d runs, want 1: %s", len(listed), rec.Body.String())
	}
	if listed[0].Ref != "abc1234" || listed[0].SHA != "" {
		t.Errorf("queued run kept ref %q / sha %q, want the ref and no resolved sha", listed[0].Ref, listed[0].SHA)
	}
	rec = request(t, h, "GET", "/v1/runs/"+id, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "passed") {
		t.Errorf("get = %d %s", rec.Code, rec.Body.String())
	}
	rec = request(t, h, "POST", "/v1/runs/"+id+"/cancel", "")
	if rec.Code != 200 || len(runner.cancels) != 1 {
		t.Errorf("cancel = %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(t, h, "DELETE", "/v1/runs/"+id, ""); rec.Code != 204 {
		t.Errorf("delete = %d", rec.Code)
	}
	if rec = request(t, h, "GET", "/v1/runs/"+id, ""); rec.Code != 404 {
		t.Errorf("get after delete = %d", rec.Code)
	}
}

func TestRunEventsReplay(t *testing.T) {
	s, _ := testServer(t)
	ctx := context.Background()
	run := store.Run{ID: "run-1", Status: "passed"}
	if err := s.Store.Put(ctx, run); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.PutArtifact(ctx, "run-1", "events.jsonl", []byte("{\"type\":\"step\"}\n")); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest("GET", "/v1/runs/run-1/events", nil)
	req = req.WithContext(ctx)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "data: {\"type\":\"step\"}") {
		t.Fatalf("events = %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "text/event-stream") {
		t.Errorf("content type = %q", rec.Header().Get("Content-Type"))
	}
}

func TestParseEventsRejectsMalformedLine(t *testing.T) {
	if _, err := parseEvents([]byte("{\"type\":\"step\"}\nnot json\n")); err == nil {
		t.Error("malformed NDJSON must fail")
	}
	if got, err := parseEvents([]byte("{}\n\n")); err != nil || len(got) != 1 {
		t.Errorf("parseEvents = %v, %v", got, err)
	}
}

func TestSuiteCoverageEndpoint(t *testing.T) {
	s, _ := testServer(t)
	rec := request(t, s.Handler(), "GET", "/v1/suite/coverage", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "unusedKeywords") {
		t.Fatalf("coverage = %d %s", rec.Code, rec.Body.String())
	}
}

func TestRunReportEndpoint(t *testing.T) {
	s, _ := testServer(t)
	ctx := context.Background()
	run := store.Run{ID: "run-1", Status: "passed"}
	if err := s.Store.Put(ctx, run); err != nil {
		t.Fatal(err)
	}
	raw := `{"SuiteDescription":"Scenarios Suite","SuiteSucceeded":true,"SpecReports":[{"LeafNodeText":"Login","State":"passed"}]}`
	if err := s.Store.PutArtifact(ctx, "run-1", "ginkgo.json", []byte(raw)); err != nil {
		t.Fatal(err)
	}
	rec := request(t, s.Handler(), "GET", "/v1/runs/run-1/report?format=junit", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "<testsuite") {
		t.Fatalf("report = %d %s", rec.Code, rec.Body.String())
	}
}

func TestRunReportMissingRawArtifact(t *testing.T) {
	s, _ := testServer(t)
	ctx := context.Background()
	if err := s.Store.Put(ctx, store.Run{ID: "run-1", Status: "passed"}); err != nil {
		t.Fatal(err)
	}
	rec := request(t, s.Handler(), "GET", "/v1/runs/run-1/report", "")
	if rec.Code != 404 {
		t.Fatalf("missing ginkgo artifact = %d", rec.Code)
	}
}

func TestUnknownRunEvents404(t *testing.T) {
	s, _ := testServer(t)
	rec := request(t, s.Handler(), "GET", "/v1/runs/run-absent/events", "")
	if rec.Code != 404 {
		t.Fatalf("unknown run events = %d", rec.Code)
	}
}

func TestCompleteLinesKeepsPartialLine(t *testing.T) {
	data := []byte("one\ntwo\npartial")
	lines, next := completeLines(data, 0)
	if len(lines) != 2 || lines[0] != "one" || lines[1] != "two" || next != 8 {
		t.Fatalf("lines = %v, next = %d", lines, next)
	}
	lines, next = completeLines(data, next)
	if len(lines) != 0 || next != 8 {
		t.Fatalf("partial line was emitted: %v, %d", lines, next)
	}
}

func TestQueuePrunesExpiredKeys(t *testing.T) {
	q := NewQueue(1)
	now := time.Now()
	q.now = func() time.Time { return now }

	// The sweep only runs once the table is large; fill it like a busy server.
	for i := 0; i < submittedFloor; i++ {
		q.submitted[fmt.Sprintf("key-%d", i)] = &submission{done: make(chan struct{}), at: now.Add(-submittedTTL - time.Hour)}
	}
	_, err := q.Submit(context.Background(), "fresh", func(context.Context) (string, error) { return "id-1", nil })
	if err != nil {
		t.Fatal(err)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.submitted) != 1 {
		t.Errorf("table = %d entries, want only the fresh key", len(q.submitted))
	}
	if _, ok := q.submitted["fresh"]; !ok {
		t.Error("the fresh idempotency key was swept")
	}
}

func TestQueueSizeDoesNotBreakIdempotency(t *testing.T) {
	q := NewQueue(4)
	calls := 0
	fn := func(context.Context) (string, error) {
		calls++
		time.Sleep(10 * time.Millisecond)
		return "run-y", nil
	}
	ids := make([]string, 6)
	done := make(chan struct{}, len(ids))
	for i := range ids {
		go func(i int) {
			ids[i], _ = q.Submit(context.Background(), "same-key", fn)
			done <- struct{}{}
		}(i)
	}
	for range ids {
		<-done
	}
	if calls != 1 {
		t.Errorf("fn called %d times with four slots, want 1", calls)
	}
	for _, id := range ids {
		if id != "run-y" {
			t.Errorf("result = %q, want run-y", id)
		}
	}
}

func TestQueueConcurrentIdempotency(t *testing.T) {
	q := NewQueue(1)
	calls := 0
	fn := func(context.Context) (string, error) {
		calls++
		time.Sleep(10 * time.Millisecond)
		return "run-x", nil
	}
	results := make([]string, 4)
	done := make(chan struct{}, 4)
	for i := range results {
		go func(i int) {
			id, _ := q.Submit(context.Background(), "key", fn)
			results[i] = id
			done <- struct{}{}
		}(i)
	}
	for range results {
		<-done
	}
	if calls != 1 {
		t.Errorf("fn called %d times, want 1", calls)
	}
	for _, id := range results {
		if id != "run-x" {
			t.Errorf("result = %q, want run-x", id)
		}
	}
}
