package suite

import "encoding/json"

// Keyword is one reusable step implementation: endpoint + declared conditions (D11).
// Filled by the registry/astx scan from 0.1.2 on.
type Keyword struct {
	Service    string   `json:"service"`
	Endpoint   string   `json:"endpoint"`
	Conditions []string `json:"conditions,omitempty"`
	Source     string   `json:"source,omitempty"` // file:line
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
