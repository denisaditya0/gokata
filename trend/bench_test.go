package trend

import (
	"fmt"
	"testing"
	"time"
)

func benchPoints() []Point {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	states := []string{"passed", "failed", "skipped"}
	points := make([]Point, 1000)
	for i := range points {
		specs := make([]Spec, 10)
		for j := range specs {
			specs[j] = Spec{Name: fmt.Sprintf("scenario-%d", j%20), State: states[(i+j)%len(states)]}
		}
		points[i] = Point{RunID: fmt.Sprintf("run-%d", i), Status: states[i%3], StartedAt: base.Add(time.Duration(i) * time.Minute), Specs: specs}
	}
	return points
}

func BenchmarkTrend1000(b *testing.B) {
	points := benchPoints()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Trend(points, 10)
	}
}

func BenchmarkFlakes1000(b *testing.B) {
	points := benchPoints()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Flakes(points, 3)
	}
}
