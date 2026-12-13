package features_test

// Journey-map scanner. Because scenarios are registered as data (suite.Step
// slices), the flow graph can be built with no execution.
//
// Flat journey graph: all scenarios are collected into a single flow with NO
// grouping (no subgraph per service/container). Each step is a shared node and
// each scenario is a directed edge labelled with the scenario name. Scenario
// labels (env + project) are collected and shown on the entry node.
//
// Enable with GOKATA_MODE=scan and GOKATA_EMIT=graph (legacy: GRAPH_MODE=true
// DRY_RUN=true), e.g.:
//   GOKATA_MODE=scan GOKATA_EMIT=graph,events GOKATA_EVENTS_FILE=events.jsonl go test ./tests/scenarios -run TestFeatures
//
// Note: use `go test` (not `ginkgo run --dry-run`). Ginkgo's own --dry-run
// skips It bodies, so the validators never run and nothing gets captured.
//
// Output paths: GRAPH_OUT (default: journey.mmd) and GRAPH_JSON (default: journey.json).

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/state"
	"github.com/denisaditya0/gokata/suite"
	. "github.com/onsi/ginkgo/v2"
)

var graphMode = state.HasEmit(state.EmitGraph)

var _ = ReportAfterSuite("journey scanner", func(_ Report) {
	if !graphMode {
		return
	}

	scenarios := suite.Scenarios()

	mmdPath := os.Getenv("GRAPH_OUT")
	if mmdPath == "" {
		mmdPath = "journey.mmd"
	}
	if err := os.WriteFile(mmdPath, []byte(buildJourney(scenarios)), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "graph: failed to write %s: %v\n", mmdPath, err)
		return
	}

	jsonPath := os.Getenv("GRAPH_JSON")
	if jsonPath == "" {
		jsonPath = "journey.json"
	}
	model := buildGraphModel(scenarios)
	attachAssertions(&model, readAssertions())
	produces, requires := readFlow()
	attachFlow(&model, produces, requires)
	data, err := json.MarshalIndent(model, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "graph: failed to marshal json: %v\n", err)
		return
	}
	if err := os.WriteFile(jsonPath, data, 0644); err != nil {
		fmt.Fprintf(os.Stderr, "graph: failed to write %s: %v\n", jsonPath, err)
		return
	}

	fmt.Printf("\n🗺  Journey map written to %s and %s (%d scenarios)\n", mmdPath, jsonPath, len(scenarios))
})

// --- JSON model (for the web dashboard / REST API) ---

// GraphModel is the full, self-describing scenario graph served to the UI.
type GraphModel struct {
	Scenarios []ScenarioNode `json:"scenarios"`
	Services  []string       `json:"services"`
	Projects  []string       `json:"projects"`
	Envs      []string       `json:"envs"`
	Nodes     []StepNode     `json:"nodes"`
	Edges     []Edge         `json:"edges"`
}

type ScenarioNode struct {
	Name     string    `json:"name"`
	Service  string    `json:"service"`
	Services []string  `json:"services"`
	Journey  bool      `json:"journey"`
	Env      []string  `json:"env"`
	Project  []string  `json:"project"`
	Steps    []Step    `json:"steps"`
	Deps     []DataDep `json:"deps,omitempty"`
}

// DataDep is a context (produce -> require) edge between two steps.
type DataDep struct {
	From string `json:"from"`
	To   string `json:"to"`
	Key  string `json:"key"`
}

// --- Assertions (captured in dry-run via EVENTS_FILE) ---

// readFlow loads produces/requires edges from the events file.
type flowEvent struct {
	Step string `json:"step"`
	Key  string `json:"key"`
}

func readFlow() (produces, requires []flowEvent) {
	path := events.Path()
	if path == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var ev struct {
			Type string          `json:"type"`
			Data json.RawMessage `json:"data"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		var f flowEvent
		switch ev.Type {
		case "produces":
			if json.Unmarshal(ev.Data, &f) == nil {
				produces = append(produces, f)
			}
		case "requires":
			if json.Unmarshal(ev.Data, &f) == nil {
				requires = append(requires, f)
			}
		}
	}
	return produces, requires
}

// attachFlow maps produces/requires onto steps and builds data edges between
// the step that writes a key and every step that reads it.
func attachFlow(m *GraphModel, produces, requires []flowEvent) {
	prodByKey := map[string][]string{} // key -> steps that produce it
	for _, p := range produces {
		prodByKey[p.Key] = appendUnique(prodByKey[p.Key], p.Step)
	}

	for si := range m.Scenarios {
		sc := &m.Scenarios[si]
		var order []string
		for sti := range sc.Steps {
			st := &sc.Steps[sti]
			stepName := fmt.Sprintf("hit %s from %s with condition %s", st.Endpoint, st.Service, st.Condition)
			order = append(order, stepName)
			for _, p := range produces {
				if p.Step == stepName {
					st.Produces = appendUnique(st.Produces, p.Key)
				}
			}
			for _, r := range requires {
				if r.Step == stepName {
					st.Requires = appendUnique(st.Requires, r.Key)
				}
			}
		}

		// Data edges: a step that requires key K depends on the nearest previous
		// step in the same scenario that produces K.
		for i, st := range sc.Steps {
			for _, key := range st.Requires {
				from := nearestProducer(order, i, key, prodByKey)
				if from != "" {
					sc.Deps = append(sc.Deps, DataDep{From: from, To: order[i], Key: key})
				}
			}
		}
	}
}

func nearestProducer(order []string, idx int, key string, prodByKey map[string][]string) string {
	for j := idx - 1; j >= 0; j-- {
		for _, step := range prodByKey[key] {
			if step == order[j] {
				return step
			}
		}
	}
	return ""
}

func appendUnique(s []string, v string) []string {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

// assertionEvent mirrors suite.Check as written to the events file.
type assertionEvent struct {
	Step     string      `json:"step"`
	Kind     string      `json:"kind"`
	Path     string      `json:"path"`
	Expected interface{} `json:"expected"`
	Desc     string      `json:"desc"`
}

// readAssertions loads assertion events from the events file (if any).
func readAssertions() []assertionEvent {
	path := events.Path()
	if path == "" {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []assertionEvent
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var ev struct {
			Type string          `json:"type"`
			Data json.RawMessage `json:"data"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil || ev.Type != "assertion" {
			continue
		}
		var a assertionEvent
		if json.Unmarshal(ev.Data, &a) == nil {
			out = append(out, a)
		}
	}
	return out
}

// attachAssertions maps "hit <endpoint> from <service> with condition <cond>"
// back onto the matching scenario step, deduplicating repeats.
func attachAssertions(m *GraphModel, events []assertionEvent) {
	for si := range m.Scenarios {
		sc := &m.Scenarios[si]
		for sti := range sc.Steps {
			st := &sc.Steps[sti]
			stepName := fmt.Sprintf("hit %s from %s with condition %s", st.Endpoint, st.Service, st.Condition)
			seen := map[string]bool{}
			for _, ev := range events {
				if ev.Step != stepName || seen[ev.Kind+"|"+ev.Path] {
					continue
				}
				seen[ev.Kind+"|"+ev.Path] = true
				st.Asserts = append(st.Asserts, StepAssert{
					Kind: ev.Kind, Path: ev.Path, Expected: ev.Expected, Desc: ev.Desc,
				})
			}
		}
	}
}

type Step struct {
	Endpoint  string       `json:"endpoint"`
	Service   string       `json:"service"`
	Condition string       `json:"condition"`
	Asserts   []StepAssert `json:"asserts,omitempty"`
	Requires  []string     `json:"requires,omitempty"`
	Produces  []string     `json:"produces,omitempty"`
}

type StepAssert struct {
	Kind     string      `json:"kind"`
	Path     string      `json:"path,omitempty"`
	Expected interface{} `json:"expected,omitempty"`
	Desc     string      `json:"desc,omitempty"`
}

type StepNode struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Service   string `json:"service"`
	Endpoint  string `json:"endpoint"`
	Condition string `json:"condition"`
}

type Edge struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Scenario string `json:"scenario"`
	Cross    bool   `json:"crossService"`
}

func buildGraphModel(scenarios []suite.S) GraphModel {
	m := GraphModel{}
	serviceSet := map[string]bool{}
	projectSet := map[string]bool{}
	envSet := map[string]bool{}
	nodeSeen := map[string]bool{}

	for _, sc := range scenarios {
		services := suite.ServicesOf(sc)
		for _, s := range services {
			serviceSet[s] = true
		}
		if sc.Service != "" {
			serviceSet[sc.Service] = true
		}
		for _, p := range sc.Project {
			projectSet[p] = true
		}
		for _, e := range sc.Env {
			envSet[e] = true
		}

		node := ScenarioNode{
			Name:     sc.Name,
			Service:  sc.Service,
			Services: services,
			Journey:  suite.IsJourney(sc),
			Env:      nonNil(sc.Env),
			Project:  nonNil(sc.Project),
		}
		for _, st := range sc.Steps {
			node.Steps = append(node.Steps, Step{Endpoint: st.Endpoint, Service: st.Service, Condition: st.Condition})
			id := nodeID(st)
			if !nodeSeen[id] {
				nodeSeen[id] = true
				m.Nodes = append(m.Nodes, StepNode{
					ID: id, Label: st.Endpoint + "/" + st.Condition,
					Service: st.Service, Endpoint: st.Endpoint, Condition: st.Condition,
				})
			}
		}
		m.Scenarios = append(m.Scenarios, node)

		// Flow edges: start -> step1 -> step2 ...
		from := scenarioStartID(sc)
		for _, st := range sc.Steps {
			to := nodeID(st)
			m.Edges = append(m.Edges, Edge{
				From: from, To: to, Scenario: sc.Name,
				Cross: from != scenarioStartID(sc) && crossService(from, to, m.Nodes),
			})
			from = to
		}
	}

	m.Services = sortedKeys(serviceSet)
	m.Projects = sortedKeys(projectSet)
	m.Envs = sortedKeys(envSet)
	return m
}

func crossService(from, to string, nodes []StepNode) bool {
	svc := func(id string) string {
		for _, n := range nodes {
			if n.ID == id {
				return n.Service
			}
		}
		return ""
	}
	f, t := svc(from), svc(to)
	return f != "" && t != "" && f != t
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func buildJourney(scenarios []suite.S) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%%%% Journey map: %d scenarios (no execution)\n", len(scenarios))
	b.WriteString("flowchart TD\n")

	// Collect every step node (shared across scenarios) and every label.
	seen := map[string]bool{}
	nodeDef := map[string]string{}
	projectSet := map[string]bool{}
	serviceSet := map[string]bool{}
	envSet := map[string]bool{}

	for _, sc := range scenarios {
		if sc.Service != "" {
			serviceSet[sc.Service] = true
		}
		for _, e := range sc.Env {
			envSet[e] = true
		}
		for _, p := range sc.Project {
			projectSet[p] = true
		}
		for _, step := range sc.Steps {
			id := nodeID(step)
			if seen[id] {
				continue
			}
			seen[id] = true
			nodeDef[id] = fmt.Sprintf("%s/%s", step.Endpoint, step.Condition)
		}
	}

	// Emit step nodes (flat, no grouping).
	for _, sc := range scenarios {
		for _, step := range sc.Steps {
			id := nodeID(step)
			if nodeDef[id] == "" {
				continue
			}
			fmt.Fprintf(&b, "  %s[\"%s\"]\n", id, nodeDef[id])
			delete(nodeDef, id)
		}
	}

	// Emit scenario entry nodes with their collected labels.
	b.WriteString("\n  %% scenario entry points (labels collected)\n")
	for _, sc := range scenarios {
		if len(sc.Steps) == 0 {
			continue
		}
		labels := suite.LabelsFor(sc)
		display := escape(sc.Name)
		if len(labels) > 0 {
			display += " <br/> " + strings.Join(labels, " ")
		}
		fmt.Fprintf(&b, "  %s([\"%s\"])\n", scenarioStartID(sc), display)
	}

	// Emit scenario flows as labelled edges.
	b.WriteString("\n  %% scenario flows\n")
	for _, sc := range scenarios {
		if len(sc.Steps) == 0 {
			continue
		}
		from := scenarioStartID(sc)
		for i, step := range sc.Steps {
			to := nodeID(step)
			if i == 0 {
				fmt.Fprintf(&b, "  %s -->|%s| %s\n", from, escape(sc.Name), to)
			} else {
				fmt.Fprintf(&b, "  %s --> %s\n", from, to)
			}
			from = to
		}
	}

	// Collected label buckets (project / service / env).
	writeBuckets(&b, projectSet, serviceSet, envSet)

	return b.String()
}

func writeBuckets(b *strings.Builder, projectSet, serviceSet, envSet map[string]bool) {
	writeSet(b, "project", projectSet)
	writeSet(b, "service", serviceSet)
	writeSet(b, "env", envSet)
}

func writeSet(b *strings.Builder, name string, set map[string]bool) {
	if len(set) == 0 {
		return
	}
	vals := make([]string, 0, len(set))
	for v := range set {
		vals = append(vals, v)
	}
	sort.Strings(vals)
	fmt.Fprintf(b, "\n  %%%% %s: %s\n", name, strings.Join(vals, ", "))
}

// scenarioStartID returns a stable, unique node id for a scenario entry.
func scenarioStartID(sc suite.S) string {
	id := "start_" + sanitize(sc.Name)
	if id == "start_" {
		id = "start_anon"
	}
	return id
}

// nodeID returns a stable id for a step, based only on its identity (not the
// scenario), so the same step is shared across flows.
func nodeID(s suite.Step) string {
	return "n_" + sanitize(s.Service+"_"+s.Endpoint+"_"+s.Condition)
}

func sanitize(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	return b.String()
}

func escape(s string) string {
	return strings.NewReplacer("\"", "'", "(", " ", ")", " ").Replace(s)
}
