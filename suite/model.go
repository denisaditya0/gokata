package suite

import (
	"encoding/json"

	"github.com/denisaditya0/gokata/events"
)

// Assert is one captured validation: the structured form of a Check.
type Assert struct {
	Kind     string `json:"kind"`
	Path     string `json:"path,omitempty"`
	Expected any    `json:"expected,omitempty"`
	Desc     string `json:"desc,omitempty"` // intent, e.g. "status is 200"
}

// Branch is one condition-specific slice of a keyword (DESIGN §4.2).
type Branch struct {
	Condition string   `json:"condition"`
	Requires  []string `json:"requires,omitempty"`
	Produces  []string `json:"produces,omitempty"`
	Fixtures  []string `json:"fixtures,omitempty"`
	Asserts   []Assert `json:"asserts,omitempty"`
}

// Keyword is one reusable step implementation: endpoint + its detail.
// Static fields come from astx; the dataflow and asserts are filled by scan.
type Keyword struct {
	Service    string   `json:"service"`
	Endpoint   string   `json:"endpoint"`
	Conditions []string `json:"conditions,omitempty"`
	Requires   []string `json:"requires,omitempty"`
	Produces   []string `json:"produces,omitempty"`
	Fixtures   []string `json:"fixtures,omitempty"`
	Asserts    []Assert `json:"asserts,omitempty"`
	Branches   []Branch `json:"branches,omitempty"`
	Source     string   `json:"source,omitempty"` // file:line
}

// Dep is a dataflow edge between two steps in one scenario: the step at To
// reads a context key that the step at From wrote. Services qualify the
// endpoints, because one journey can touch the same endpoint name in two
// services.
type Dep struct {
	From        string `json:"from"`
	To          string `json:"to"`
	Key         string `json:"key"`
	FromService string `json:"fromService,omitempty"`
	ToService   string `json:"toService,omitempty"`
}

// Model is the versioned JSON form of a suite. Generated, never hand-edited.
type Model struct {
	SuiteVersion int        `json:"suiteVersion"`
	Scenarios    []Scenario `json:"scenarios"`
	Keywords     []Keyword  `json:"keywords,omitempty"`
}

// BuildModel stamps scenarios with the current wire version (D13).
func BuildModel(scenarios []Scenario) Model {
	return Model{SuiteVersion: ModelVersion, Scenarios: scenarios}
}

func (m Model) JSON() ([]byte, error) {
	return json.MarshalIndent(m, "", "  ")
}

// RedactedJSON marshals the model with §5.3 secrets masked. Use this whenever
// the model leaves the process (files, reports, REST).
func (m Model) RedactedJSON() ([]byte, error) {
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return nil, err
	}
	return json.MarshalIndent(events.Redact(generic), "", "  ")
}
