package graph

import (
	"sort"

	"github.com/denisaditya0/gokata/suite"
)

// Mindmap is the suite tree: root → service → endpoint → condition → detail.
// It is built from keywords (the reusable truth); scenarios only contribute
// condition-specific dataflow where the keyword has no branch for it.
type Mindmap struct {
	Name     string          `json:"name"`
	Services []ServiceBranch `json:"services"`
}

// ServiceBranch is one service with its keywords.
type ServiceBranch struct {
	Name      string           `json:"name"`
	Endpoints []EndpointBranch `json:"endpoints"`
}

// EndpointBranch is one keyword, keyed by endpoint.
type EndpointBranch struct {
	Name       string            `json:"name"`
	Source     string            `json:"source,omitempty"`
	Conditions []ConditionBranch `json:"conditions"`
}

// ConditionBranch is one condition with the detail a keyword performs there.
type ConditionBranch struct {
	Name     string         `json:"name"`
	Asserts  []suite.Assert `json:"asserts,omitempty"`
	Requires []string       `json:"requires,omitempty"`
	Produces []string       `json:"produces,omitempty"`
	Fixtures []string       `json:"fixtures,omitempty"`
}

func (m *Mindmap) service(name string) *ServiceBranch {
	for i := range m.Services {
		if m.Services[i].Name == name {
			return &m.Services[i]
		}
	}
	m.Services = append(m.Services, ServiceBranch{Name: name})
	return &m.Services[len(m.Services)-1]
}

func (s *ServiceBranch) endpoint(name string) *EndpointBranch {
	for i := range s.Endpoints {
		if s.Endpoints[i].Name == name {
			return &s.Endpoints[i]
		}
	}
	s.Endpoints = append(s.Endpoints, EndpointBranch{Name: name})
	return &s.Endpoints[len(s.Endpoints)-1]
}

// BuildMindmap projects the model onto the keyword tree. Ordering is sorted
// at every level, so the same model always yields the same tree.
func BuildMindmap(m suite.Model) Mindmap {
	mm := Mindmap{Name: "Suite"}
	stepData := scenarioFlow(m.Scenarios)

	keywords := append([]suite.Keyword(nil), m.Keywords...)
	sort.Slice(keywords, func(i, j int) bool {
		if keywords[i].Service != keywords[j].Service {
			return keywords[i].Service < keywords[j].Service
		}
		return keywords[i].Endpoint < keywords[j].Endpoint
	})

	for _, k := range keywords {
		endpoint := mm.service(k.Service).endpoint(k.Endpoint)
		if endpoint.Source == "" {
			endpoint.Source = k.Source
		}
		for _, name := range conditionsOf(k, stepData) {
			endpoint.Conditions = append(endpoint.Conditions, conditionAt(k, stepData, name))
		}
		sort.Slice(endpoint.Conditions, func(i, j int) bool {
			return endpoint.Conditions[i].Name < endpoint.Conditions[j].Name
		})
	}
	return mm
}

type stepKey struct {
	service   string
	endpoint  string
	condition string
}

// flow is the condition-specific dataflow observed in the scenarios.
type flow struct {
	requires []string
	produces []string
}

func scenarioFlow(scenarios []suite.Scenario) map[stepKey]flow {
	out := map[stepKey]flow{}
	for _, sc := range scenarios {
		for _, st := range sc.Steps {
			key := stepKey{st.Service, st.Endpoint, st.Condition}
			f := out[key]
			f.requires = appendUniques(f.requires, st.Requires...)
			f.produces = appendUniques(f.produces, st.Produces...)
			out[key] = f
		}
	}
	return out
}

func conditionsOf(k suite.Keyword, stepData map[stepKey]flow) []string {
	seen := map[string]bool{}
	var out []string
	add := func(name string) {
		if name != "" && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	for _, c := range k.Conditions {
		add(c)
	}
	for _, b := range k.Branches {
		add(b.Condition)
	}
	for key := range stepData {
		if key.service == k.Service && key.endpoint == k.Endpoint {
			add(key.condition)
		}
	}
	if len(out) == 0 {
		add("default")
	}
	return out
}

func conditionAt(k suite.Keyword, stepData map[stepKey]flow, name string) ConditionBranch {
	c := ConditionBranch{Name: name}
	var req, prod []string

	// A branch is the most specific source; scenario steps add dataflow a
	// branch missed. The flat rollup is only used when neither has any.
	for _, b := range k.Branches {
		if b.Condition != name {
			continue
		}
		c.Asserts = cloneAsserts(b.Asserts)
		req = appendUniques(req, b.Requires...)
		prod = appendUniques(prod, b.Produces...)
		c.Fixtures = appendUniques(c.Fixtures, b.Fixtures...)
	}
	found := stepData[stepKey{k.Service, k.Endpoint, name}]
	req = appendUniques(req, found.requires...)
	prod = appendUniques(prod, found.produces...)

	if len(req) == 0 {
		req = k.Requires
	}
	if len(prod) == 0 {
		prod = k.Produces
	}
	if len(c.Asserts) == 0 {
		c.Asserts = cloneAsserts(k.Asserts)
	}
	if len(c.Fixtures) == 0 {
		c.Fixtures = cloneStrings(k.Fixtures)
	}
	c.Requires = cloneStrings(req)
	c.Produces = cloneStrings(prod)
	sort.Strings(c.Requires)
	sort.Strings(c.Produces)
	sort.Strings(c.Fixtures)
	return c
}

func appendUniques(list []string, vs ...string) []string {
	for _, v := range vs {
		if v == "" {
			continue
		}
		found := false
		for _, x := range list {
			if x == v {
				found = true
				break
			}
		}
		if !found {
			list = append(list, v)
		}
	}
	return list
}
