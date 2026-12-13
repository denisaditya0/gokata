// Package suite holds the scenario model: the declarative Step/Scenario types,
// their registration with Ginkgo, and the label helpers built on top of them.
package suite

import (
	"fmt"

	"github.com/denisaditya0/gokata/dsl"
	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/httpx"
	"github.com/denisaditya0/gokata/state"
	. "github.com/onsi/ginkgo/v2"
)

// Step is a single introspectable test step. Unlike a closure, a Step is
// plain data, so the whole scenario graph can be scanned without running
// anything.
type Step struct {
	Endpoint  string `json:"endpoint" yaml:"endpoint"`
	Service   string `json:"service" yaml:"service"`
	Condition string `json:"condition" yaml:"condition"`
}

type Scenario struct {
	Name      string
	Service   string // set from the Describe container label by RunScenarios
	Env       []string
	Project   []string
	Serial    bool
	Steps     []Step
	StepsFunc func() // optional escape hatch for dynamic steps; runs after Steps
}

// S is a deprecated alias for Scenario (D7). It will be removed at v1.0.0.
type S = Scenario

// runSteps executes the declarative Steps slice, then the optional StepsFunc.
func (sc Scenario) runSteps() {
	for _, step := range sc.Steps {
		dsl.Hit(step.Endpoint).FromService(step.Service).WithCondition(step.Condition)
	}
	if sc.StepsFunc != nil {
		sc.StepsFunc()
	}
}

// registry holds every scenario registered via RunScenarios, so external
// tooling (e.g. the graph builder / REST API) can scan them without running.
var registry []Scenario

// Scenarios returns a copy of every registered scenario.
func Scenarios() []Scenario {
	out := make([]Scenario, len(registry))
	copy(out, registry)
	return out
}

// ServicesOf returns the distinct services a scenario's steps actually touch
// (derived from Steps, in first-seen order).
func ServicesOf(sc Scenario) []string {
	seen := map[string]bool{}
	var out []string
	for _, st := range sc.Steps {
		if st.Service != "" && !seen[st.Service] {
			seen[st.Service] = true
			out = append(out, st.Service)
		}
	}
	return out
}

// IsJourney reports whether a scenario crosses more than one service boundary.
func IsJourney(sc Scenario) bool { return len(ServicesOf(sc)) > 1 }

// LabelsFor returns the flattened labels for a scenario (service + env + project).
func LabelsFor(sc Scenario) []string {
	var groups [][]string
	if sc.Service != "" {
		groups = append(groups, []string{sc.Service})
	}
	groups = append(groups, sc.Env, sc.Project)
	return buildLabels(groups...)
}

// RunScenarios registers and runs scenarios under a service label (typically the
// Describe container's label). The service is stored on every scenario so
// external tooling (graph builder / REST API) can scan it without running.
func RunScenarios(service string, scenarios []Scenario) {
	for i := range scenarios {
		scenarios[i].Service = service
	}
	registry = append(registry, scenarios...)
	for _, sc := range scenarios {
		sc := sc
		labels := LabelsFor(sc)

		runFunc := func() {
			state.Ctx().Clear()
			httpx.ResetScenarioLogs()
			state.Ctx().LoadTestData(sc.Name)

			events.EmitEvent(events.EventScenarioStart, map[string]interface{}{
				"name": sc.Name, "labels": labels,
			})

			if state.ListMode {
				fmt.Printf("\n%s\n", sc.Name)
			}
			sc.runSteps()

			events.EmitEvent(events.EventScenarioEnd, map[string]interface{}{
				"name": sc.Name, "status": "passed",
			})

			if logs := httpx.GetScenarioLogs(); len(logs) > 0 {
				AddReportEntry("http_logs", ReportEntryVisibilityNever, logs)
			}
		}

		if sc.Serial {
			if len(labels) > 0 {
				It(sc.Name, Serial, Label(labels...), runFunc)
			} else {
				It(sc.Name, Serial, runFunc)
			}
		} else {
			if len(labels) > 0 {
				It(sc.Name, Label(labels...), runFunc)
			} else {
				It(sc.Name, runFunc)
			}
		}
	}
}

func buildLabels(groups ...[]string) []string {
	var labels []string
	for _, group := range groups {
		labels = append(labels, group...)
	}
	return labels
}
