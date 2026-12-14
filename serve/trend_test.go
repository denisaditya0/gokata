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
)

func seedTrendRuns(t *testing.T, s *Server) []store.Run {
	t.Helper()
	ctx := context.Background()
	base := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	runs := []store.Run{
		{ID: "run-1", Status: "passed", CreatedAt: base, Labels: map[string][]string{"stage": {"sit"}}},
		{ID: "run-2", Status: "failed", CreatedAt: base.Add(24 * time.Hour), Labels: map[string][]string{"stage": {"sit"}}},
		{ID: "run-3", Status: "passed", CreatedAt: base.Add(48 * time.Hour)},
		{ID: "run-4", Status: "passed", CreatedAt: base.Add(72 * time.Hour)},
	}
	reports := map[string]string{
		"run-1": `{"suiteDescription":"ref","suiteSucceeded":true,"specReports":[{"leafNodeText":"Get product","state":"passed"}]}`,
		"run-2": `{"suiteDescription":"ref","suiteSucceeded":false,"specReports":[{"leafNodeText":"Get product","state":"failed","failure":{"message":"status 500 token=abc"}}]}`,
		"run-3": `{"suiteDescription":"ref","suiteSucceeded":true,"specReports":[{"leafNodeText":"Get product","state":"passed"}]}`,
	}
	for _, run := range runs {
		if err := s.Store.Put(ctx, run); err != nil {
			t.Fatal(err)
		}
		if raw, ok := reports[run.ID]; ok {
			if err := s.Store.PutArtifact(ctx, run.ID, "ginkgo.json", []byte(raw)); err != nil {
				t.Fatal(err)
			}
		}
	}
	return runs
}

func TestTrendEndpoint(t *testing.T) {
	s, _ := testServer(t)
	seedTrendRuns(t, s)
	h := s.Handler()
	rec := request(t, h, "GET", "/v1/runs/trend?window=4&buckets=2", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("trend = %d %s", rec.Code, rec.Body.String())
	}
	var result trendResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Window != 4 || len(result.Buckets) == 0 {
		t.Fatalf("trend = %+v", result)
	}
	total := 0
	for _, bucket := range result.Buckets {
		total += bucket.Runs
		if bucket.RunPassRate < 0 || bucket.RunPassRate > 1 || bucket.SpecPassRate < 0 || bucket.SpecPassRate > 1 {
			t.Errorf("rate out of range: %+v", bucket)
		}
	}
	if total != 4 {
		t.Errorf("bucketed runs = %d, want 4", total)
	}
	rec = request(t, h, "GET", "/v1/runs/trend?label=stage:sit", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	total = 0
	for _, bucket := range result.Buckets {
		total += bucket.Runs
	}
	if total != 2 {
		t.Errorf("filtered runs = %d, want 2", total)
	}
	if rec = request(t, h, "GET", "/v1/runs/trend?label=bad", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid label = %d", rec.Code)
	}
	if rec = request(t, h, "GET", "/v1/runs/trend?window=1001", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid window = %d", rec.Code)
	}
}

func TestCollectPointsKeepsOrderWithBadArtifacts(t *testing.T) {
	s, _ := testServer(t)
	ctx := context.Background()
	base := time.Now().UTC().Add(-4 * time.Hour)
	raw := `{"suiteDescription":"ref","suiteSucceeded":true,"specReports":[{"leafNodeText":"Login","state":"passed"}]}`
	for i := 1; i <= 4; i++ {
		id := fmt.Sprintf("run-%d", i)
		if err := s.Store.Put(ctx, store.Run{ID: id, Status: "passed", CreatedAt: base.Add(time.Duration(i) * time.Hour)}); err != nil {
			t.Fatal(err)
		}
		switch i {
		case 1, 3:
			if err := s.Store.PutArtifact(ctx, id, "ginkgo.json", []byte(raw)); err != nil {
				t.Fatal(err)
			}
		case 2:
			if err := s.Store.PutArtifact(ctx, id, "ginkgo.json", []byte("{")); err != nil {
				t.Fatal(err)
			}
		}
	}
	req := httptest.NewRequest("GET", "/v1/runs/trend", nil)
	points, err := s.collectPoints(req, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 4 {
		t.Fatalf("points = %d, want 4", len(points))
	}
	for i, point := range points {
		want := fmt.Sprintf("run-%d", i+1)
		if point.RunID != want {
			t.Errorf("points[%d] = %s, want %s", i, point.RunID, want)
		}
		if len(point.Specs) != 0 && i != 0 && i != 2 {
			t.Errorf("points[%d] has specs from a bad artifact", i)
		}
	}
	if len(points[0].Specs) != 1 || len(points[2].Specs) != 1 {
		t.Errorf("good artifacts not parsed: %+v", points)
	}
}

func TestFlakesEndpoint(t *testing.T) {
	s, _ := testServer(t)
	seedTrendRuns(t, s)
	h := s.Handler()
	rec := request(t, h, "GET", "/v1/runs/flakes?window=4&minRuns=3", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("flakes = %d %s", rec.Code, rec.Body.String())
	}
	var result flakesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Flakes) != 1 || result.Flakes[0].Name != "Get product" {
		t.Fatalf("flakes = %+v", result)
	}
	if result.Flakes[0].Runs != 3 || result.Flakes[0].Passed != 2 || result.Flakes[0].Failed != 1 {
		t.Errorf("counts = %+v", result.Flakes[0])
	}
	if strings.Contains(rec.Body.String(), "status 500") {
		t.Error("spec message leaked into response")
	}
	rec = request(t, h, "GET", "/v1/runs/flakes?window=1&minRuns=3", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || len(result.Flakes) != 0 {
		t.Fatalf("no window flakes = %s, %v", rec.Body.String(), err)
	}
	if rec = request(t, h, "GET", "/v1/runs/flakes?minRuns=1", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid minRuns = %d", rec.Code)
	}
}
