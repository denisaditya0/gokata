package graph

import (
	"encoding/json"
	"sort"

	"github.com/denisaditya0/gokata/suite"
)

// Journey is the flat journey graph (DESIGN §7): every step is one shared
// node, and every scenario is a labelled walk over those nodes. It is a pure
// function of the suite model — capture supplies the dataflow, nothing here
// executes.
type Journey struct {
	Scenarios []Scenario `json:"scenarios"`
	Services  []string   `json:"services"`
	Projects  []string   `json:"projects"`
	Envs      []string   `json:"envs"`
	Nodes     []Node     `json:"nodes"`
	Edges     []Edge     `json:"edges"`
}

// Scenario is one scenario as the graph shows it, with its steps expanded and
// the dataflow edges collected inside it.
type Scenario struct {
	ID          string              `json:"id"` // entry node id
	Name        string              `json:"name"`
	Service     string              `json:"service"`
	Services    []string            `json:"services"`
	Journey     bool                `json:"journey"`
	Env         []string            `json:"env"`
	Project     []string            `json:"project"`
	Labels      []string            `json:"labels,omitempty"`      // flattened display labels
	LabelGroups map[string][]string `json:"labelGroups,omitempty"` // client namespaces (D10)
	Steps       []Step              `json:"steps"`
	Deps        []Dep               `json:"deps,omitempty"`
}

// Step is one scenario step. Asserts come from the matching keyword branch;
// requires/produces come from scan capture.
type Step struct {
	Node      string         `json:"node"` // shared node id
	Endpoint  string         `json:"endpoint"`
	Service   string         `json:"service"`
	Condition string         `json:"condition"`
	Asserts   []suite.Assert `json:"asserts,omitempty"`
	Requires  []string       `json:"requires,omitempty"`
	Produces  []string       `json:"produces,omitempty"`
}

// Dep is a context edge: To reads a key that From wrote.
type Dep struct {
	From string `json:"from"`
	To   string `json:"to"`
	Key  string `json:"key"`
}

// Node is a step identity shared by every scenario that walks it.
type Node struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Service   string `json:"service"`
	Endpoint  string `json:"endpoint"`
	Condition string `json:"condition"`
}

// Edge is one hop: a scenario entry into its first step, then step to step.
type Edge struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Scenario string `json:"scenario"`
	Cross    bool   `json:"crossService"`
}

// BuildJourney projects the model onto the journey graph. Ordering follows the
// model (scenarios, steps) with sorted label buckets, so repeated builds are
// byte-identical.
func BuildJourney(m suite.Model) Journey {
	j := Journey{}
	keywords := indexKeywords(m.Keywords)

	services := map[string]bool{}
	projects := map[string]bool{}
	envs := map[string]bool{}
	seenNode := map[string]bool{}

	for _, sc := range m.Scenarios {
		for _, s := range suite.ServicesOf(sc) {
			services[s] = true
		}
		if sc.Service != "" {
			services[sc.Service] = true
		}
		for _, p := range sc.Project {
			projects[p] = true
		}
		for _, e := range sc.Env {
			envs[e] = true
		}

		node := Scenario{
			ID:          startID(sc),
			Name:        sc.Name,
			Service:     sc.Service,
			Services:    suite.ServicesOf(sc),
			Journey:     suite.IsJourney(sc),
			Env:         nonNil(sc.Env),
			Project:     nonNil(sc.Project),
			Labels:      suite.LabelsFor(sc),
			LabelGroups: cloneLabelGroups(sc.Labels),
		}
		for _, st := range sc.Steps {
			id := nodeID(st)
			node.Steps = append(node.Steps, Step{
				Node:      id,
				Endpoint:  st.Endpoint,
				Service:   st.Service,
				Condition: st.Condition,
				Asserts:   stepAsserts(keywords, st),
				Requires:  cloneStrings(st.Requires),
				Produces:  cloneStrings(st.Produces),
			})
			if !seenNode[id] {
				seenNode[id] = true
				j.Nodes = append(j.Nodes, Node{
					ID:        id,
					Label:     st.Endpoint + "/" + st.Condition,
					Service:   st.Service,
					Endpoint:  st.Endpoint,
					Condition: st.Condition,
				})
			}
		}
		node.Deps = journeyDeps(sc.Deps)
		j.Scenarios = append(j.Scenarios, node)

		from := node.ID
		for _, st := range node.Steps {
			j.Edges = append(j.Edges, Edge{
				From: from, To: st.Node, Scenario: sc.Name,
				Cross: from != node.ID && crossService(from, st.Node, j.Nodes),
			})
			from = st.Node
		}
	}

	j.Services = sortedKeys(services)
	j.Projects = sortedKeys(projects)
	j.Envs = sortedKeys(envs)
	return j
}

func indexKeywords(in []suite.Keyword) map[string]suite.Keyword {
	out := make(map[string]suite.Keyword, len(in))
	for _, k := range in {
		out[keywordID(k.Service, k.Endpoint)] = k
	}
	return out
}

// stepAsserts prefers the branch matching the step condition; a keyword with
// no branch for it falls back to the flat rollup.
func stepAsserts(keywords map[string]suite.Keyword, st suite.Step) []suite.Assert {
	kw, ok := keywords[keywordID(st.Service, st.Endpoint)]
	if !ok {
		return nil
	}
	for _, b := range kw.Branches {
		if b.Condition == st.Condition && len(b.Asserts) > 0 {
			return cloneAsserts(b.Asserts)
		}
	}
	return cloneAsserts(kw.Asserts)
}

func keywordID(service, endpoint string) string {
	return service + "\x00" + endpoint
}

func journeyDeps(in []suite.Dep) []Dep {
	if len(in) == 0 {
		return nil
	}
	out := make([]Dep, len(in))
	for i, d := range in {
		out[i] = Dep{From: d.From, To: d.To, Key: d.Key}
	}
	return out
}

func crossService(from, to string, nodes []Node) bool {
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
	return append([]string(nil), s...)
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func cloneStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	return append([]string(nil), in...)
}

func cloneLabelGroups(in map[string][]string) map[string][]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string][]string, len(in))
	for name, values := range in {
		out[name] = append([]string(nil), values...)
	}
	return out
}

func cloneAsserts(in []suite.Assert) []suite.Assert {
	if len(in) == 0 {
		return nil
	}
	out := make([]suite.Assert, len(in))
	for i, a := range in {
		out[i] = a
		if a.Expected == nil {
			continue
		}
		// Expected is any: keep map/slice values from aliasing the model.
		raw, err := json.Marshal(a.Expected)
		if err != nil {
			continue
		}
		var v any
		if json.Unmarshal(raw, &v) == nil {
			out[i].Expected = v
		}
	}
	return out
}
