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

func parseLabelFilters(r *http.Request) ([]store.LabelFilter, error) {
	var labels []store.LabelFilter
	for _, constraint := range r.URL.Query()["label"] {
		parts := strings.SplitN(constraint, ":", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return nil, fmt.Errorf("invalid label %q (want namespace:value)", constraint)
		}
		labels = append(labels, store.LabelFilter{Namespace: parts[0], Value: parts[1]})
	}
	return labels, nil
}

// pageFromRequest turns GET /v1/runs query parameters into a store page.
func pageFromRequest(r *http.Request) (store.Page, error) {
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
	page := store.Page{
		Project: r.URL.Query().Get("project"),
		Ref:     r.URL.Query().Get("ref"),
	}
	var err error
	if page.Limit, err = parse("limit"); err != nil {
		return store.Page{}, err
	}
	if page.Offset, err = parse("offset"); err != nil {
		return store.Page{}, err
	}
	for _, status := range strings.Split(r.URL.Query().Get("status"), ",") {
		if status != "" {
			page.Statuses = append(page.Statuses, status)
		}
	}
	if page.Labels, err = parseLabelFilters(r); err != nil {
		return store.Page{}, err
	}
	return page, nil
}
