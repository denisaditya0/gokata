package serve

import (
	"fmt"
	"net/http"
	"strconv"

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
		http.Error(w, "trend: "+err.Error(), http.StatusInternalServerError)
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
		http.Error(w, "flakes: "+err.Error(), http.StatusInternalServerError)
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
// Only spec names and states leave the artifacts; messages stay unread.
func (s *Server) collectPoints(r *http.Request, window int) ([]trend.Point, error) {
	runs, err := s.Store.List(r.Context())
	if err != nil {
		return nil, err
	}
	runs, err = filterRuns(runs, r)
	if err != nil {
		return nil, err
	}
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
	points := make([]trend.Point, 0, len(terminal))
	for _, run := range terminal {
		point := trend.Point{RunID: run.ID, Status: run.Status, StartedAt: run.CreatedAt}
		raw, err := s.Store.GetArtifact(r.Context(), run.ID, "ginkgo.json")
		if err == nil {
			if result, err := report.Normalize(run.ID, raw, nil); err == nil {
				for _, spec := range result.Specs {
					point.Specs = append(point.Specs, trend.Spec{Name: spec.Name, State: spec.State})
				}
			}
		}
		points = append(points, point)
	}
	return points, nil
}
