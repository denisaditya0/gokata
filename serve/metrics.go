package serve

import (
	"fmt"
	"net/http"
	"strings"
)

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

	counts := map[string]map[string]int{}
	if runs, err := s.Store.List(r.Context()); err == nil {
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
	out.WriteString("# TYPE gokata_runs_total counter\n")
	for project, statuses := range counts {
		for status, count := range statuses {
			fmt.Fprintf(&out, "gokata_runs_total{project=%q,status=%q} %d\n", project, status, count)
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
