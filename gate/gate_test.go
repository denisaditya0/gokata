package gate

import (
	"testing"

	"github.com/denisaditya0/gokata/report"
)

func run(status string, specs ...report.Spec) report.RunResult {
	return report.RunResult{RunID: "run-1", Status: status, Specs: specs}
}

func pass(name string) report.Spec { return report.Spec{Name: name, State: "passed"} }
func fail(name string) report.Spec { return report.Spec{Name: name, State: "failed"} }

func TestEvaluatePassRateAndCounts(t *testing.T) {
	result := run("failed", pass("a"), pass("b"), fail("c"),
		report.Spec{Name: "d", State: "skipped"},
		report.Spec{Name: "e", State: "passed", Flaky: true})

	verdict := Evaluate(result, Policy{RequirePass: false, MaxFailures: -1, MaxFlakes: -1})
	summary := verdict.Summary
	if summary.Passed != 3 || summary.Failed != 1 || summary.Skipped != 1 || summary.Flakes != 1 {
		t.Errorf("summary = %+v", summary)
	}
	if summary.PassRate != 0.75 {
		t.Errorf("pass rate = %v, want 0.75", summary.PassRate)
	}
	if len(verdict.Violations) != 0 {
		t.Errorf("no checks were requested, got %v", verdict.Violations)
	}
}

func TestEvaluatePolicyViolations(t *testing.T) {
	result := run("failed", pass("a"), fail("b"), report.Spec{Name: "c", State: "passed", Flaky: true})
	cases := []struct {
		name   string
		policy Policy
		want   int
	}{
		{"no checks", Policy{RequirePass: false, MaxFailures: -1, MaxFlakes: -1}, 0},
		{"require pass", Policy{RequirePass: true, MaxFailures: -1, MaxFlakes: -1}, 1},
		{"pass rate", Policy{RequirePass: false, MinPassRate: 0.9, MaxFailures: -1, MaxFlakes: -1}, 1},
		{"pass rate met", Policy{RequirePass: false, MinPassRate: 0.4, MaxFailures: -1, MaxFlakes: -1}, 0},
		{"max failures", Policy{RequirePass: false, MaxFailures: 0, MaxFlakes: -1}, 1},
		{"max flakes", Policy{RequirePass: false, MaxFailures: -1, MaxFlakes: 0}, 1},
		{"all met", Policy{RequirePass: false, MinPassRate: 0.5, MaxFailures: 1, MaxFlakes: 1}, 0},
	}
	for _, tc := range cases {
		verdict := Evaluate(result, tc.policy)
		if len(verdict.Violations) != tc.want {
			t.Errorf("%s: violations = %v, want %d", tc.name, verdict.Violations, tc.want)
		}
		if (len(verdict.Violations) == 0) != verdict.OK() {
			t.Errorf("%s: OK disagrees with violations", tc.name)
		}
	}
}

func TestEvaluateFourFailuresAndEmptyRun(t *testing.T) {
	verdict := Evaluate(run("failed"), Policy{RequirePass: false, MaxFailures: -1, MaxFlakes: -1})
	if verdict.Summary.PassRate != 0 || !verdict.OK() {
		t.Errorf("empty run = %+v", verdict)
	}
	verdict = Evaluate(run("passed", fail("a"), fail("b")), Policy{RequirePass: false, MinPassRate: 0.5, MaxFailures: -1, MaxFlakes: -1})
	if len(verdict.Violations) != 1 {
		t.Errorf("zero pass rate = %+v", verdict)
	}
}
