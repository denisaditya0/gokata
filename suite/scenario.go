// Package suite holds the scenario model: the declarative Step/Scenario types,
// their registration with Ginkgo, and the label helpers built on top of them.
package suite

import (
	"fmt"
	"sort"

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

// Scenario is the unit of execution and reporting; the YAML format (§4.1)
// unmarshals straight into it.
type Scenario struct {
	Name    string              `json:"name" yaml:"scenario"`
	Service string              `json:"service" yaml:"service"`                   // owner; set by RunScenarios from the Describe label
	Data    string              `json:"data,omitempty" yaml:"data,omitempty"`     // fixture key (D8), never the display name
	Labels  map[string][]string `json:"labels,omitempty" yaml:"labels,omitempty"` // client namespaces (D10)
	Serial  bool                `json:"serial,omitempty" yaml:"serial,omitempty"` // opt out of parallel runs (D6)
	Steps   []Step              `json:"steps" yaml:"steps"`

	// Legacy flat labels of the Go-table runtime path; superseded by Labels,
	// removed together with it (D10).
	Env     []string `json:"-" yaml:"-"`
	Project []string `json:"-" yaml:"-"`

	StepsFunc func() `json:"-" yaml:"-"` // runtime-only; never serialized
}

// S is a deprecated alias for Scenario (D7). It will be removed at v1.0.0.
type S = Scenario

// fixtureKey returns the test-data key for a scenario: the explicit `data:`
// value when set, otherwise the display name (D8).
func fixtureKey(sc Scenario) string {
	if sc.Data != "" {
		return sc.Data
	}
	return sc.Name
}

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

// LabelsFor flattens service + legacy labels + client namespace values (D10),
// namespaces in sorted order for stable output.
func LabelsFor(sc Scenario) []string {
	var groups [][]string
	if sc.Service != "" {
		groups = append(groups, []string{sc.Service})
	}
	groups = append(groups, sc.Env, sc.Project)

	namespaces := make([]string, 0, len(sc.Labels))
	for ns := range sc.Labels {
		namespaces = append(namespaces, ns)
	}
	sort.Strings(namespaces)
	for _, ns := range namespaces {
		groups = append(groups, sc.Labels[ns])
	}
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
			state.Ctx().LoadTestData(fixtureKey(sc))

			events.EmitEvent(events.EventScenarioStart, map[string]interface{}{
				"name": sc.Name, "labels": labels,
			})

			if state.CurrentMode() == state.Validate {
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
