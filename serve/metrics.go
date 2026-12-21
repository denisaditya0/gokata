package serve

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/denisaditya0/gokata/store"
)

// metricsCacheTTL bounds how stale a non-CounterStore run count may be.
const metricsCacheTTL = 5 * time.Second

// metricCounts prefers the store's own counters and otherwise caches a List
// snapshot for metricsCacheTTL, so a scrape does not scan the store per request.
func (s *Server) metricCounts(ctx context.Context) map[string]map[string]int {
	if counter, ok := s.Store.(store.CounterStore); ok {
		if counts, err := counter.Counts(ctx); err == nil {
			return counts
		}
	}

	s.metricsMu.Lock()
	defer s.metricsMu.Unlock()
	now := s.nowTime()
	if s.metricsCounts != nil && now.Sub(s.metricsAt) < metricsCacheTTL {
		return s.metricsCounts
	}
	counts := map[string]map[string]int{}
	if runs, err := s.Store.List(ctx); err == nil {
		for _, run := range runs {
			project := run.Project
			if project == "" {
				project = "default"
			}
			if counts[project] == nil {
				counts[project] = map[string]int{}
			}
			counts[project][run.Status]++
		}
	}
	s.metricsCounts, s.metricsAt = counts, now
	return counts
}

func (s *Server) nowTime() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// getMetrics renders Prometheus text exposition. It is intentionally outside
// /v1 and auth like the probes: the deployment binds loopback and scrapes it
// from the same network.
func (s *Server) getMetrics(w http.ResponseWriter, r *http.Request) {
	up := 1
	if reporter, ok := s.Runner.(HealthReporter); ok && !reporter.Healthy() {
		up = 0
	}

	var out strings.Builder
	out.WriteString("# TYPE gokata_up gauge\n")
	fmt.Fprintf(&out, "gokata_up %d\n", up)

	counts := s.metricCounts(r.Context())
	out.WriteString("# TYPE gokata_runs gauge\n")
	for project, statuses := range counts {
		for status, count := range statuses {
			fmt.Fprintf(&out, "gokata_runs{project=%q,status=%q} %d\n", project, status, count)
		}
	}

	if reporter, ok := s.Runner.(QueueReporter); ok {
		queue := reporter.Queue()
		out.WriteString("# TYPE gokata_queue_slots gauge\n")
		fmt.Fprintf(&out, "gokata_queue_slots %d\n", queue.Slots)
		out.WriteString("# TYPE gokata_queue_running gauge\n")
		fmt.Fprintf(&out, "gokata_queue_running %d\n", queue.Running)
		out.WriteString("# TYPE gokata_queue_waiting gauge\n")
		fmt.Fprintf(&out, "gokata_queue_waiting %d\n", queue.Waiting)
	}

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = w.Write([]byte(out.String()))
}
