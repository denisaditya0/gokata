// Package gate evaluates a stored run against a quality policy. It reads only
// the normalized report, so a run is judged by its results, not by its exit
// code.
package gate

import (
	"fmt"
	"strings"

	"github.com/denisaditya0/gokata/report"
)

// Policy is the quality bar. A rate of zero is off; a count limit of zero
// allows nothing, so use -1 to disable a count.
type Policy struct {
	MinPassRate float64
	MaxFailures int
	MaxFlakes   int
	RequirePass bool
}

// Summary counts the run's specs.
type Summary struct {
	RunID    string  `json:"runId"`
	Status   string  `json:"status"`
	Filter   string  `json:"filter,omitempty"`
	Passed   int     `json:"passed"`
	Failed   int     `json:"failed"`
	Skipped  int     `json:"skipped"`
	Flakes   int     `json:"flakes"`
	PassRate float64 `json:"passRate"`
}

// Verdict is the result of applying a policy.
type Verdict struct {
	Summary    Summary  `json:"summary"`
	Violations []string `json:"violations,omitempty"`
}

// OK reports whether the policy was met.
func (v Verdict) OK() bool { return len(v.Violations) == 0 }

// Evaluate applies policy to a normalized run. Skipped and pending specs count
// toward neither side of the pass rate.
func Evaluate(result report.RunResult, policy Policy) Verdict {
	summary := Summary{RunID: result.RunID, Status: result.Status, Filter: result.Filter}
	for _, spec := range result.Specs {
		switch {
		case specFailed(spec.State):
			summary.Failed++
		case specSkipped(spec.State):
			summary.Skipped++
		default:
			summary.Passed++
		}
		if spec.Flaky {
			summary.Flakes++
		}
	}
	if total := summary.Passed + summary.Failed; total > 0 {
		summary.PassRate = float64(summary.Passed) / float64(total)
	}
	return evaluateSummary(summary, policy)
}

func evaluateSummary(summary Summary, policy Policy) Verdict {
	verdict := Verdict{Summary: summary}
	if policy.RequirePass && summary.Status != "passed" {
		verdict.Violations = append(verdict.Violations,
			fmt.Sprintf("run status is %q, want passed", summary.Status))
	}
	if policy.MinPassRate > 0 && summary.PassRate < policy.MinPassRate {
		verdict.Violations = append(verdict.Violations,
			fmt.Sprintf("pass rate %.3f is below %.3f", summary.PassRate, policy.MinPassRate))
	}
	if policy.MaxFailures >= 0 && summary.Failed > policy.MaxFailures {
		verdict.Violations = append(verdict.Violations,
			fmt.Sprintf("%d failed spec(s) exceeds %d", summary.Failed, policy.MaxFailures))
	}
	if policy.MaxFlakes >= 0 && summary.Flakes > policy.MaxFlakes {
		verdict.Violations = append(verdict.Violations,
			fmt.Sprintf("%d flaky spec(s) exceeds %d", summary.Flakes, policy.MaxFlakes))
	}
	return verdict
}

// specFailed mirrors report's renderer classification: anything that did not
// pass and was not deliberately skipped is a failure.
func specFailed(state string) bool {
	switch strings.ToLower(state) {
	case "failed", "panicked", "timedout", "timed_out", "aborted", "interrupted", "error":
		return true
	}
	return false
}

func specSkipped(state string) bool {
	switch strings.ToLower(state) {
	case "skipped", "pending", "ignored":
		return true
	}
	return false
}
