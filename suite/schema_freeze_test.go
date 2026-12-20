package suite

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

// TestScenarioSchemaMatchesFrozenFile guards the v1.0.0 suite schema freeze:
// parser and checked-in editor schema must stay byte-identical until a
// deliberate breaking change bumps suiteVersion.
func TestScenarioSchemaMatchesFrozenFile(t *testing.T) {
	got, err := ScenarioSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	want, err := os.ReadFile("../scenario.schema.json")
	if err != nil {
		t.Fatalf("read frozen schema: %v", err)
	}
	if !bytes.Equal(bytes.TrimSpace(got), bytes.TrimSpace(want)) {
		t.Error("scenario.schema.json is stale; run `gokata suite --schema > scenario.schema.json`")
	}

	var s struct {
		Defs map[string]struct {
			Properties map[string]interface{} `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(got, &s); err != nil {
		t.Fatalf("schema is not valid JSON: %v", err)
	}
	props := s.Defs["Scenario"].Properties
	if _, ok := props["data"]; !ok {
		t.Error("frozen schema must keep the explicit data fixture fallback")
	}
	for _, gone := range []string{"env", "project"} {
		if _, ok := props[gone]; ok {
			t.Errorf("frozen schema must not carry removed field %q", gone)
		}
	}
}
