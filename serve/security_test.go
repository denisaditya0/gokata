package serve

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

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
