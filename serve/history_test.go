package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/denisaditya0/gokata/store"
)

func TestRunFiltersAndPagination(t *testing.T) {
	s, _ := testServer(t)
	ctx := context.Background()
	now := time.Now().UTC()
	seed := []store.Run{
		{ID: "run-a", Status: "passed", CreatedAt: now.Add(-3 * time.Hour), Labels: map[string][]string{"stage": {"sit"}}},
		{ID: "run-b", Status: "failed", CreatedAt: now.Add(-2 * time.Hour), Labels: map[string][]string{"stage": {"sit"}, "ticket": {"PROJ-1"}}},
		{ID: "run-c", Status: "passed", CreatedAt: now.Add(-time.Hour), Labels: map[string][]string{"stage": {"uat"}}},
	}
	for _, run := range seed {
		if err := s.Store.Put(ctx, run); err != nil {
			t.Fatal(err)
		}
	}
	h := s.Handler()
	rec := request(t, h, "GET", "/v1/runs", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "run-a") {
		t.Fatalf("default list = %d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Total-Count"); got != "3" {
		t.Errorf("X-Total-Count = %q, want 3", got)
	}
	rec = request(t, h, "GET", "/v1/runs?status=passed", "")
	if rec.Header().Get("X-Total-Count") != "2" || strings.Contains(rec.Body.String(), "run-b") {
		t.Fatalf("status filter = %d %s", rec.Code, rec.Body.String())
	}
	rec = request(t, h, "GET", "/v1/runs?label=stage:sit&label=ticket:PROJ-1", "")
	if rec.Header().Get("X-Total-Count") != "1" || !strings.Contains(rec.Body.String(), "run-b") {
		t.Fatalf("label filter = %d %s", rec.Code, rec.Body.String())
	}
	rec = request(t, h, "GET", "/v1/runs?limit=1&offset=1", "")
	if rec.Header().Get("X-Total-Count") != "3" || !strings.Contains(rec.Body.String(), "run-b") ||
		strings.Contains(rec.Body.String(), "run-a") {
		t.Fatalf("page = %d %s", rec.Code, rec.Body.String())
	}
	if rec = request(t, h, "GET", "/v1/runs?label=bad", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid label = %d", rec.Code)
	}
	if rec = request(t, h, "GET", "/v1/runs?limit=-1", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid limit = %d", rec.Code)
	}
}

func TestRunHistoryFromEvents(t *testing.T) {
	s, _ := testServer(t)
	ctx := context.Background()
	if err := s.Store.Put(ctx, store.Run{ID: "run-1", Status: "passed"}); err != nil {
		t.Fatal(err)
	}
	stream := `{"type":"scenario_start","timestamp":"2026-12-14T00:00:00Z","data":{"name":"Login","token":"secret"}}` + "\n"
	if err := s.Store.PutArtifact(ctx, "run-1", "events.jsonl", []byte(stream)); err != nil {
		t.Fatal(err)
	}
	rec := request(t, s.Handler(), "GET", "/v1/runs/run-1/history", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("history = %d %s", rec.Code, rec.Body.String())
	}
	var result runHistory
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.RunID != "run-1" || result.Status != "passed" || len(result.Events) != 1 {
		t.Fatalf("history = %+v", result)
	}
	data, ok := result.Events[0].Data.(map[string]any)
	if !ok || data["token"] != "***" {
		t.Errorf("event data not redacted: %v", result.Events[0].Data)
	}
	if rec = request(t, s.Handler(), "GET", "/v1/runs/absent/history", ""); rec.Code != http.StatusNotFound {
		t.Errorf("unknown run = %d", rec.Code)
	}
	if err := s.Store.Put(ctx, store.Run{ID: "run-2", Status: "queued"}); err != nil {
		t.Fatal(err)
	}
	rec = request(t, s.Handler(), "GET", "/v1/runs/run-2/history", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"events":[]`) {
		t.Fatalf("history without events = %d %s", rec.Code, rec.Body.String())
	}
}
