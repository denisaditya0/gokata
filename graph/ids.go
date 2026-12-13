package graph

import (
	"strings"

	"github.com/denisaditya0/gokata/suite"
)

// nodeID is a stable id for a step identity, independent of the scenario, so
// the same step is one shared node across flows.
func nodeID(s suite.Step) string {
	return "n_" + sanitize(s.Service+"_"+s.Endpoint+"_"+s.Condition)
}

// startID is a stable id for a scenario entry node.
func startID(sc suite.Scenario) string {
	id := "start_" + sanitize(sc.Name)
	if id == "start_" {
		id = "start_anon"
	}
	return id
}

// sanitize keeps letters and digits, mapping everything else to '_' so the id
// is valid in every renderer.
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
