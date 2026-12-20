package serve

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/suite"
)

type errorStore struct{ store.Store }

func (errorStore) Get(context.Context, string) (store.Run, error) {
	return store.Run{}, errors.New("secret path /private/reports")
}

func TestReportAndHistoryNeverLeakSecrets(t *testing.T) {
	t.Setenv("GOKATA_TEST_TOKEN", "supersecretvalue")
	s, _ := testServer(t)
	ctx := context.Background()
	if err := s.Store.Put(ctx, store.Run{ID: "run-1", Status: "failed"}); err != nil {
		t.Fatal(err)
	}
	raw := `{"suiteDescription":"ref","suiteSucceeded":false,"specReports":[{"leafNodeText":"Login","state":"failed","failure":{"message":"failure supersecretvalue"}}]}`
	if err := s.Store.PutArtifact(ctx, "run-1", "ginkgo.json", []byte(raw)); err != nil {
		t.Fatal(err)
	}
	stream := `{"type":"scenario_end","timestamp":"2026-12-14T00:00:00Z","data":{"name":"Login","status":"failed","error":"failure supersecretvalue"}}` + "\n"
	if err := s.Store.PutArtifact(ctx, "run-1", "events.jsonl", []byte(stream)); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	for _, format := range []string{"json", "junit", "markdown", "html"} {
		rec := request(t, h, "GET", "/v1/runs/run-1/report?format="+format, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", format, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "supersecretvalue") {
			t.Errorf("%s leaked secret: %s", format, rec.Body.String())
		}
	}
	rec := request(t, h, "GET", "/v1/runs/run-1/history", "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "supersecretvalue") {
		t.Fatalf("history = %d %s", rec.Code, rec.Body.String())
	}
	rec = request(t, h, "GET", "/v1/runs/run-1/events", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "data:") {
		t.Fatalf("SSE = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "supersecretvalue") {
		t.Fatalf("SSE leaked secret: %s", rec.Body.String())
	}
}

func TestStoreErrorIsGeneric(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(errorStore{st}, suite.Model{SuiteVersion: suite.ModelVersion})
	rec := request(t, s.Handler(), "GET", "/v1/runs/run-1/report", "")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "/private/reports") {
		t.Errorf("internal path leaked: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "internal error") {
		t.Errorf("body = %s", rec.Body.String())
	}
}

func TestSecurityHeadersOnAPIResponses(t *testing.T) {
	s, _ := testServer(t)
	s.Auth = BasicAuth(map[string]string{"alice": "s3cr3t"}, "gokata")
	ctx := context.Background()
	if err := s.Store.Put(ctx, store.Run{ID: "run-1", Status: "passed"}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		path   string
		auth   bool
		status int
	}{
		{"/v1/suite", true, http.StatusOK},
		{"/v1/suite", false, http.StatusUnauthorized},
		{"/v1/runs/missing", true, http.StatusNotFound},
		{"/v1/runs/run-1/events", true, http.StatusOK},
	}
	for _, tc := range cases {
		req := httptest.NewRequest("GET", tc.path, nil)
		if tc.auth {
			req.SetBasicAuth("alice", "s3cr3t")
		}
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Fatalf("GET %s = %d, want %d: %s", tc.path, rec.Code, tc.status, rec.Body.String())
		}
		for header, want := range map[string]string{
			"X-Content-Type-Options": "nosniff",
			"X-Frame-Options":        "DENY",
			"Referrer-Policy":        "no-referrer",
		} {
			if got := rec.Header().Get(header); got != want {
				t.Errorf("GET %s %s = %q, want %q", tc.path, header, got, want)
			}
		}
	}
}

func TestRefValidation(t *testing.T) {
	s, runner := testServer(t)
	for _, ref := range []string{
		"-main", "a..b", "a b", "a?b", "a[b", "x.lock", "a/b.lock", "HEAD",
		"a@{1}", "a//b", ".hidden", "a/b/", "refs/heads/", "origin/",
		strings.Repeat("a", 256),
	} {
		body := fmt.Sprintf(`{"ref":%q,"mode":"scan"}`, ref)
		rec := request(t, s.Handler(), "POST", "/v1/runs", body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("ref %q = %d %s", ref, rec.Code, rec.Body.String())
		}
	}
	if runner.starts != 0 {
		t.Errorf("invalid refs started the runner %d times", runner.starts)
	}

	for _, ref := range []string{
		"main", "feat/PAY-42", "v1.4.0", "refs/heads/main", "origin/main",
	} {
		body := fmt.Sprintf(`{"ref":%q,"mode":"scan"}`, ref)
		rec := request(t, s.Handler(), "POST", "/v1/runs", body)
		if rec.Code != http.StatusAccepted {
			t.Errorf("ref %q = %d %s", ref, rec.Code, rec.Body.String())
		}
	}

	local := &LocalRunner{}
	if err := local.ValidateRequest(RunRequest{Ref: "not a ref"}); err == nil {
		t.Error("LocalRunner.ValidateRequest accepted an invalid ref")
	}
	for _, ref := range []string{"feat/x", "abcdef1", strings.Repeat("a", 40)} {
		if err := local.ValidateRequest(RunRequest{Ref: ref}); err != nil {
			t.Errorf("LocalRunner.ValidateRequest rejected a valid ref %q: %v", ref, err)
		}
	}
}

func TestTokenBucketRefills(t *testing.T) {
	now := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	bucket := newTokenBucketAt(1, 2, clock)
	for i := 0; i < 2; i++ {
		if ok, wait := bucket.allow(); !ok || wait != 0 {
			t.Fatalf("burst %d = %v, %s", i, ok, wait)
		}
	}
	if ok, wait := bucket.allow(); ok || wait != time.Second {
		t.Fatalf("exhausted = %v, %s", ok, wait)
	}
	now = now.Add(500 * time.Millisecond)
	if ok, wait := bucket.allow(); ok || wait != 500*time.Millisecond {
		t.Fatalf("half refill = %v, %s", ok, wait)
	}
	now = now.Add(500 * time.Millisecond)
	if ok, wait := bucket.allow(); !ok || wait != 0 {
		t.Fatalf("refilled = %v, %s", ok, wait)
	}
}

func TestRunRateLimitReturns429AndRecovers(t *testing.T) {
	s, runner := testServer(t)
	now := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	s.limits.run = newTokenBucketAt(1, 2, func() time.Time { return now })
	h := s.Handler()
	body := `{"mode":"scan"}`
	for i := 0; i < 2; i++ {
		rec := request(t, h, "POST", "/v1/runs", body)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("run %d = %d %s", i, rec.Code, rec.Body.String())
		}
	}
	rec := request(t, h, "POST", "/v1/runs", body)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "1" {
		t.Fatalf("rate limited run = %d Retry-After=%q %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body.String())
	}
	if runner.starts != 2 {
		t.Errorf("runner starts = %d after 429, want 2", runner.starts)
	}
	runs, err := s.Store.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 {
		t.Errorf("stored runs = %d after 429, want 2", len(runs))
	}

	now = now.Add(time.Second)
	rec = request(t, h, "POST", "/v1/runs", body)
	if rec.Code != http.StatusAccepted {
		t.Errorf("run after refill = %d %s", rec.Code, rec.Body.String())
	}
	if runner.starts != 3 {
		t.Errorf("runner starts = %d after refill, want 3", runner.starts)
	}
}

func TestRunRejectsCrossOriginWrite(t *testing.T) {
	s, runner := testServer(t)
	req := httptest.NewRequest("POST", "/v1/runs", strings.NewReader(`{"mode":"scan"}`))
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin run = %d %s", rec.Code, rec.Body.String())
	}
	if runner.starts != 0 {
		t.Errorf("runner started %d times, want 0", runner.starts)
	}
}

func TestRebuildRateLimitReturns429(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(st, suite.Model{})
	s.Source = &SourceService{}
	now := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	s.limits.rebuild = newTokenBucketAt(0.1, 1, func() time.Time { return now })
	if ok, _ := s.limits.rebuild.allow(); !ok {
		t.Fatal("failed to drain rebuild bucket")
	}
	rec := request(t, s.Handler(), "POST", "/v1/source/rebuild", "")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "10" {
		t.Fatalf("rate limited rebuild = %d Retry-After=%q %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body.String())
	}
}

func TestRunEventsCapAndRelease(t *testing.T) {
	s, _ := testServer(t)
	s.sse.limit = 1
	ctx := context.Background()
	if err := s.Store.Put(ctx, store.Run{ID: "run-empty", Status: "running"}); err != nil {
		t.Fatal(err)
	}
	if !s.sse.acquire() {
		t.Fatal("failed to pre-acquire SSE slot")
	}
	rec := request(t, s.Handler(), "GET", "/v1/runs/run-empty/events", "")
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("full SSE = %d Retry-After=%q %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body.String())
	}
	s.sse.release()

	if err := s.Store.Put(ctx, store.Run{ID: "run-done", Status: "passed"}); err != nil {
		t.Fatal(err)
	}
	rec = request(t, s.Handler(), "GET", "/v1/runs/run-done/events", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("terminal SSE = %d %s", rec.Code, rec.Body.String())
	}
	if got := len(s.sse.slots); got != 0 {
		t.Errorf("SSE slots = %d after stream, want 0", got)
	}
}

func TestRunEventsIdleTimeout(t *testing.T) {
	s, _ := testServer(t)
	s.sse.idle = 60 * time.Millisecond
	ctx := context.Background()
	if err := s.Store.Put(ctx, store.Run{ID: "run-live", Status: "running"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.PutArtifact(ctx, "run-live", "events.jsonl", []byte(`{"type":"step"}`+"\n")); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	rec := request(t, s.Handler(), "GET", "/v1/runs/run-live/events", "")
	elapsed := time.Since(start)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"type":"step"`) {
		t.Fatalf("SSE = %d %s", rec.Code, rec.Body.String())
	}
	if elapsed > 2*time.Second {
		t.Errorf("idle SSE took %s, want under 2s", elapsed)
	}
	if got := len(s.sse.slots); got != 0 {
		t.Errorf("SSE slots = %d after idle timeout, want 0", got)
	}
}
