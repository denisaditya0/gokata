package report

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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
	Output   string `json:"output,omitempty"`
	Attempts int    `json:"attempts,omitempty"`
	Flaky    bool   `json:"flaky,omitempty"`
}

// RunResult is the normalized run: a stable shape independent of renderer.
type RunResult struct {
	RunID      string         `json:"runId"`
	Suite      string         `json:"suite,omitempty"`
	Seed       int64          `json:"seed,omitempty"`
	Status     string         `json:"status"`
	StartedAt  time.Time      `json:"startedAt"`
	Duration   string         `json:"duration,omitempty"`
	Filter     string         `json:"filter,omitempty"`
	Specs      []Spec         `json:"specs"`
	EventCount map[string]int `json:"eventCount,omitempty"`
}

// decodeReports accepts both shapes Ginkgo emits: a single object (older
// versions and hand-written fixtures) and the array written by v2's
// --ginkgo.json-report flag, including parallel runs with multiple entries.
func decodeReports(data []byte) ([]types.Report, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, errors.New("report: empty ginkgo json")
	}
	if trimmed[0] == '[' {
		var reports []types.Report
		if err := json.Unmarshal(trimmed, &reports); err != nil {
			return nil, fmt.Errorf("report: decode ginkgo json: %w", err)
		}
		if len(reports) == 0 {
			return nil, errors.New("report: empty ginkgo report array")
		}
		for _, report := range reports {
			if report.SuiteDescription == "" && len(report.SpecReports) == 0 {
				return nil, errors.New("report: empty ginkgo report")
			}
		}
		return reports, nil
	}
	var report types.Report
	if err := json.Unmarshal(trimmed, &report); err != nil {
		return nil, fmt.Errorf("report: decode ginkgo json: %w", err)
	}
	if report.SuiteDescription == "" && len(report.SpecReports) == 0 {
		return nil, errors.New("report: empty ginkgo report")
	}
	return []types.Report{report}, nil
}

// Normalize reads a Ginkgo JSON report and the event stream. Test outcome
// (passed/failed) comes from Ginkgo, never from process exit codes.
func Normalize(runID string, ginkgoJSON []byte, stream []events.Record) (RunResult, error) {
	reports, err := decodeReports(ginkgoJSON)
	if err != nil {
		return RunResult{}, err
	}
	result := RunResult{
		RunID:  runID,
		Suite:  reports[0].SuiteDescription,
		Status: "failed",
		Specs:  []Spec{},
	}
	var earliest time.Time
	var maxRunTime time.Duration
	for _, raw := range reports {
		if raw.SuiteConfig.RandomSeed != 0 && result.Seed == 0 {
			result.Seed = raw.SuiteConfig.RandomSeed
		}
		if !raw.StartTime.IsZero() && (earliest.IsZero() || raw.StartTime.Before(earliest)) {
			earliest = raw.StartTime
		}
		if raw.RunTime > maxRunTime {
			maxRunTime = raw.RunTime
		}
		for _, spec := range raw.SpecReports {
			if !spec.StartTime.IsZero() && (earliest.IsZero() || spec.StartTime.Before(earliest)) {
				earliest = spec.StartTime
			}
			// Ginkgo reports setup/teardown nodes with no leaf name; they are
			// not authored scenarios and would render as blank spec rows.
			if strings.TrimSpace(spec.LeafNodeText) == "" {
				continue
			}
			item := Spec{
				Name:     spec.LeafNodeText,
				State:    spec.State.String(),
				Duration: spec.RunTime.Round(time.Millisecond).String(),
				Output:   spec.CapturedGinkgoWriterOutput,
			}
			if spec.NumAttempts > 1 {
				item.Attempts = spec.NumAttempts
				item.Flaky = spec.State.Is(types.SpecStatePassed)
			}
			if spec.Failure.Message != "" {
				item.Message = spec.Failure.Message
			}
			result.Specs = append(result.Specs, item)
		}
	}
	result.StartedAt = earliest
	result.Duration = maxRunTime.Round(time.Millisecond).String()
	allPassed := true
	for _, raw := range reports {
		if !raw.SuiteSucceeded {
			allPassed = false
			break
		}
	}
	if allPassed {
		result.Status = "passed"
	}
	for _, record := range stream {
		if result.EventCount == nil {
			result.EventCount = map[string]int{}
		}
		result.EventCount[record.Type]++
	}
	return result, nil
}
