package report

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/denisaditya0/gokata/events"
	"github.com/onsi/ginkgo/v2/types"
)

// Spec is one scenario outcome.
type Spec struct {
	Name     string `json:"name"`
	State    string `json:"state"`
	Message  string `json:"message,omitempty"`
	Duration string `json:"duration,omitempty"`
}

// RunResult is the normalised run: a stable shape independent of renderer.
type RunResult struct {
	RunID      string         `json:"runId"`
	Suite      string         `json:"suite,omitempty"`
	Status     string         `json:"status"`
	StartedAt  time.Time      `json:"startedAt"`
	Duration   string         `json:"duration,omitempty"`
	Specs      []Spec         `json:"specs"`
	EventCount map[string]int `json:"eventCount,omitempty"`
}

// Normalize reads a Ginkgo JSON report and the event stream. Test outcome
// (passed/failed) comes from Ginkgo, never from process exit codes.
func Normalize(runID string, ginkgoJSON []byte, stream []events.Record) (RunResult, error) {
	var raw types.Report
	if err := json.Unmarshal(ginkgoJSON, &raw); err != nil {
		return RunResult{}, fmt.Errorf("report: decode ginkgo json: %w", err)
	}
	result := RunResult{
		RunID:  runID,
		Suite:  raw.SuiteDescription,
		Status: "failed",
		Specs:  []Spec{},
	}
	if raw.SuiteSucceeded {
		result.Status = "passed"
	}
	if len(raw.SpecReports) > 0 {
		result.StartedAt = raw.SpecReports[0].StartTime
		result.Duration = raw.RunTime.Round(time.Millisecond).String()
	}
	for _, spec := range raw.SpecReports {
		item := Spec{
			Name:     spec.LeafNodeText,
			State:    spec.State.String(),
			Duration: spec.RunTime.Round(time.Millisecond).String(),
		}
		if spec.Failure.Message != "" {
			item.Message = spec.Failure.Message
		}
		result.Specs = append(result.Specs, item)
	}
	for _, record := range stream {
		if result.EventCount == nil {
			result.EventCount = map[string]int{}
		}
		result.EventCount[record.Type]++
	}
	return result, nil
}
