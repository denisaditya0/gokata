package serve

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/store"
)

type historyEvent struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Data      any    `json:"data"`
}

type runHistory struct {
	RunID  string         `json:"runId"`
	Status string         `json:"status"`
	Events []historyEvent `json:"events"`
}

// runHistory returns the persisted event timeline of one run. The runner's
// in-memory state machine is never used: its transitions are not persisted.
func (s *Server) runHistory(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	run, err := s.Store.Get(r.Context(), id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	result := runHistory{RunID: run.ID, Status: run.Status, Events: []historyEvent{}}
	redactor := events.NewRedactor()
	data, err := s.Store.GetArtifact(r.Context(), id, "events.jsonl")
	if err == nil {
		records, err := events.Parse(data)
		if err != nil {
			writeInternalError(w, err)
			return
		}
		for _, record := range records {
			var payload any
			if len(record.Data) > 0 {
				_ = json.Unmarshal(record.Data, &payload)
			}
			result.Events = append(result.Events, historyEvent{
				Type: record.Type, Timestamp: record.Timestamp, Data: redactor.Value(payload),
			})
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		writeInternalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type labelFilter struct{ namespace, value string }

func parseLabelFilters(r *http.Request) ([]labelFilter, error) {
	var labels []labelFilter
	for _, constraint := range r.URL.Query()["label"] {
		parts := strings.SplitN(constraint, ":", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return nil, fmt.Errorf("invalid label %q (want namespace:value)", constraint)
		}
		labels = append(labels, labelFilter{parts[0], parts[1]})
	}
	return labels, nil
}

func filterRuns(runs []store.Run, r *http.Request) ([]store.Run, error) {
	statuses := map[string]bool{}
	for _, status := range strings.Split(r.URL.Query().Get("status"), ",") {
		if status != "" {
			statuses[status] = true
		}
	}
	project := r.URL.Query().Get("project")
	ref := r.URL.Query().Get("ref")
	labels, err := parseLabelFilters(r)
	if err != nil {
		return nil, err
	}
	filtered := []store.Run{}
	for _, run := range runs {
		if len(statuses) > 0 && !statuses[run.Status] {
			continue
		}
		if project != "" && run.Project != project {
			continue
		}
		if ref != "" && run.Ref != ref {
			continue
		}
		match := true
		for _, label := range labels {
			found := false
			for _, value := range run.Labels[label.namespace] {
				if value == label.value {
					found = true
					break
				}
			}
			if !found {
				match = false
				break
			}
		}
		if match {
			filtered = append(filtered, run)
		}
	}
	return filtered, nil
}

func paginateRuns(runs []store.Run, r *http.Request) ([]store.Run, int, error) {
	parse := func(key string) (int, error) {
		value := r.URL.Query().Get(key)
		if value == "" {
			return 0, nil
		}
		number, err := strconv.Atoi(value)
		if err != nil || number < 0 {
			return 0, fmt.Errorf("invalid %s %q", key, value)
		}
		return number, nil
	}
	limit, err := parse("limit")
	if err != nil {
		return nil, 0, err
	}
	offset, err := parse("offset")
	if err != nil {
		return nil, 0, err
	}
	if offset > len(runs) {
		offset = len(runs)
	}
	end := len(runs)
	if limit > 0 && offset+limit < end {
		end = offset + limit
	}
	return runs[offset:end], len(runs), nil
}
