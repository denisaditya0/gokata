package serve

import (
	"fmt"
	"net/http"
	"strconv"
	"sync"

	"github.com/denisaditya0/gokata/report"
	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/trend"
)

type trendResponse struct {
	Window  int            `json:"window"`
	Buckets []trend.Bucket `json:"buckets"`
}

type flakesResponse struct {
	Window int           `json:"window"`
	Flakes []trend.Flake `json:"flakes"`
}

func (s *Server) getTrend(w http.ResponseWriter, r *http.Request) {
	window, buckets, err := trendParams(r)
	if err != nil {
		http.Error(w, "trend: "+err.Error(), http.StatusBadRequest)
		return
	}
	points, err := s.collectPoints(r, window)
	if err != nil {
		writeInternalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, trendResponse{Window: window, Buckets: trend.Trend(points, buckets)})
}

func (s *Server) getFlakes(w http.ResponseWriter, r *http.Request) {
	window, minRuns, err := flakesParams(r)
	if err != nil {
		http.Error(w, "flakes: "+err.Error(), http.StatusBadRequest)
		return
	}
	points, err := s.collectPoints(r, window)
	if err != nil {
		writeInternalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, flakesResponse{Window: window, Flakes: trend.Flakes(points, minRuns)})
}

func trendParams(r *http.Request) (int, int, error) {
	window, err := intParam(r, "window", 20, 1, 1000)
	if err != nil {
		return 0, 0, err
	}
	buckets, err := intParam(r, "buckets", 10, 1, 50)
	if err != nil {
		return 0, 0, err
	}
	if buckets > window {
		buckets = window
	}
	_, err = parseLabelFilters(r)
	return window, buckets, err
}

func flakesParams(r *http.Request) (int, int, error) {
	window, err := intParam(r, "window", 20, 1, 1000)
	if err != nil {
		return 0, 0, err
	}
	minRuns, err := intParam(r, "minRuns", 3, 2, 1000)
	if err != nil {
		return 0, 0, err
	}
	_, err = parseLabelFilters(r)
	return window, minRuns, err
}

func intParam(r *http.Request, name string, fallback, min, max int) (int, error) {
	value := r.URL.Query().Get(name)
	if value == "" {
		return fallback, nil
	}
	number, err := strconv.Atoi(value)
	if err != nil || number < min || number > max {
		return 0, fmt.Errorf("invalid %s %q (want %d..%d)", name, value, min, max)
	}
	return number, nil
}

// collectPoints reads the latest terminal runs and maps them to trend points.
// Only spec names and states leave the artifacts; messages never leave.
// scopeToDefaultBranch keeps trend input comparable: with a project but no
// explicit ref, only that project's default branch counts. Without a project
// every run stays in play.
func (s *Server) scopeToDefaultBranch(runs []store.Run, r *http.Request) []store.Run {
	project := r.URL.Query().Get("project")
	if project == "" || r.URL.Query().Get("ref") != "" {
		return runs
	}
	defaults, ok := s.Runner.(ProjectDefaults)
	if !ok {
		return runs
	}
	def := defaults.DefaultBranch(project)
	if def == "" {
		return runs
	}
	out := runs[:0]
	for _, run := range runs {
		if run.Ref == def {
			out = append(out, run)
		}
	}
	return out
}

func (s *Server) collectPoints(r *http.Request, window int) ([]trend.Point, error) {
	runs, err := s.Store.List(r.Context())
	if err != nil {
		return nil, err
	}
	page, err := pageFromRequest(r)
	if err != nil {
		return nil, err
	}
	runs = page.Filter(runs)
	runs = s.scopeToDefaultBranch(runs, r)
	terminal := []store.Run{}
	for _, run := range runs {
		switch run.Status {
		case "passed", "failed", "error", "timed_out", "cancelled":
			terminal = append(terminal, run)
		}
	}
	if len(terminal) > window {
		terminal = terminal[len(terminal)-window:]
	}
	points := make([]trend.Point, len(terminal))
	for i, run := range terminal {
		points[i] = trend.Point{RunID: run.ID, Status: run.Status, StartedAt: run.CreatedAt}
	}
	// A fixed pool bounds artifact reads; results stay in run order by index.
	const readWorkers = 8
	workers := readWorkers
	if len(terminal) < workers {
		workers = len(terminal)
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for index := range jobs {
				run := terminal[index]
				raw, err := s.Store.GetArtifact(r.Context(), run.ID, "ginkgo.json")
				if err != nil {
					continue
				}
				result, err := report.Normalize(run.ID, raw, nil)
				if err != nil {
					continue
				}
				for _, spec := range result.Specs {
					points[index].Specs = append(points[index].Specs, trend.Spec{Name: spec.Name, State: spec.State})
				}
			}
		}()
	}
	for i := range terminal {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return points, nil
}
