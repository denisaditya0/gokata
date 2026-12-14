package trend

import (
	"testing"
	"time"
)

func TestTrendEmptyAndBuckets(t *testing.T) {
	if got := Trend(nil, 10); len(got) != 0 {
		t.Errorf("empty trend = %v, want empty", got)
	}
	base := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	points := []Point{
		{Status: "passed", StartedAt: base, Specs: []Spec{{Name: "A", State: "passed"}, {Name: "B", State: "skipped"}}},
		{Status: "failed", StartedAt: base.Add(time.Hour), Specs: []Spec{{Name: "A", State: "failed"}}},
		{Status: "passed", StartedAt: base.Add(2 * time.Hour)},
	}
	buckets := Trend(points, 2)
	if len(buckets) != 2 {
		t.Fatalf("buckets = %+v, want 2", buckets)
	}
	if buckets[0].RunPassRate != 1 || buckets[0].SpecPassRate != 1 {
		t.Errorf("first bucket rates = %+v", buckets[0])
	}
	if buckets[0].SpecSkipped != 1 || buckets[1].RunPassRate != 0.5 {
		t.Errorf("second bucket = %+v", buckets[1])
	}
	same := Trend([]Point{
		{Status: "passed", StartedAt: base},
		{Status: "passed", StartedAt: base},
	}, 10)
	if len(same) != 1 {
		t.Errorf("equal timestamps = %+v, want one bucket", same)
	}
	zero := Trend([]Point{{Status: "passed", Specs: []Spec{{Name: "A", State: "skipped"}}}}, 1)
	if zero[0].SpecPassRate != 0 || zero[0].SpecFailed != 0 {
		t.Errorf("skipped-only rate = %+v, want 0", zero[0])
	}
}

func TestFlakes(t *testing.T) {
	base := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	point := func(hours int, specs ...Spec) Point {
		return Point{StartedAt: base.Add(time.Duration(hours) * time.Hour), Specs: specs}
	}
	points := []Point{
		point(0, Spec{Name: "Get product", State: "passed"}),
		point(1, Spec{Name: "Get product", State: "failed"}),
		point(2, Spec{Name: "Get product", State: "skipped"}),
		point(3, Spec{Name: "Get product", State: "passed"}, Spec{Name: "A", State: "passed"}),
		point(4, Spec{Name: "A", State: "passed"}),
		point(5, Spec{Name: "B", State: "panicked"}, Spec{Name: "B", State: "failed"}),
		point(6, Spec{Name: "B", State: "passed"}),
	}
	flakes := Flakes(points, 3)
	if len(flakes) != 1 || flakes[0].Name != "Get product" {
		t.Fatalf("flakes = %+v, want Get product only", flakes)
	}
	if flakes[0].Runs != 3 || flakes[0].Passed != 2 || flakes[0].Failed != 1 {
		t.Errorf("counts = %+v", flakes[0])
	}
	if len(flakes[0].States) != 2 || flakes[0].States[0] != "failed" {
		t.Errorf("states = %v", flakes[0].States)
	}
	if !flakes[0].FirstAt.Equal(base) || !flakes[0].LastAt.Equal(base.Add(3*time.Hour)) {
		t.Errorf("times = %+v", flakes[0])
	}
	if got := Flakes(points, 2); len(got) != 2 || got[0].Name != "B" || got[1].Name != "Get product" {
		t.Errorf("minRuns=2 = %+v, want B and Get product sorted", got)
	}
	if got := Flakes(points, 1); got != nil {
		t.Errorf("minRuns=1 = %v, want nil", got)
	}
}
