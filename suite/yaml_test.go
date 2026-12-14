package suite

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadExampleScenarios(t *testing.T) {
	scs, err := LoadScenarioDir("../scenarios")
	if err != nil {
		t.Fatalf("load examples: %v", err)
	}
	if len(scs) != 7 {
		t.Errorf("got %d scenarios, want 7", len(scs))
	}

	byName := map[string]Scenario{}
	for _, sc := range scs {
		byName[sc.Name] = sc
	}

	e2e, ok := byName["E2E: Login then get product"]
	if !ok {
		t.Fatalf("E2E scenario missing; have %v", scenarioNames(scs))
	}
	if e2e.Service != "products" {
		t.Errorf("E2E service = %q, want products", e2e.Service)
	}
	if len(e2e.Steps) != 2 {
		t.Errorf("E2E steps = %d, want 2", len(e2e.Steps))
	}

	// D10: client-namespace labels flatten into ginkgo labels alongside service.
	got := LabelsFor(e2e)
	for _, want := range []string{"products", "sit", "staging", "PROJ-123"} {
		if !contains(got, want) {
			t.Errorf("LabelsFor(E2E) = %v, missing %q", got, want)
		}
	}
}

func TestLoadScenarioFileRejectsBadInput(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want string
	}{
		{"empty list", "scenarios: []\n", "no scenarios found"},
		{"unknown key", "scenarios:\n  - scenario: X\n    servce: auth\n    steps:\n      - {endpoint: login, service: auth, condition: success}\n", "servce"},
		{"missing name", "scenarios:\n  - service: auth\n    steps:\n      - {endpoint: login, service: auth, condition: success}\n", "name is required"},
		{"no steps", "scenarios:\n  - scenario: X\n    service: auth\n", "has no steps"},
		{"step missing condition", "scenarios:\n  - scenario: X\n    steps:\n      - {endpoint: login, service: auth}\n", "needs endpoint, service and condition"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeYAML(t, tc.yaml)
			_, err := LoadScenarioFile(path)
			if err == nil {
				t.Fatal("expected an error, got none")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want substring %q", err, tc.want)
			}
		})
	}
}

func TestDuplicateScenarioRejectedAcrossFiles(t *testing.T) {
	dir := t.TempDir()
	body := "scenarios:\n  - scenario: Dup\n    steps:\n      - {endpoint: a, service: b, condition: c}\n"
	for _, name := range []string{"a.yml", "b.yml"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	_, err := LoadScenarioDir(dir)
	if err == nil || !strings.Contains(err.Error(), "E005") {
		t.Fatalf("expected E005 duplicate error, got %v", err)
	}
}

func TestBuildModelEmitsSuiteVersion(t *testing.T) {
	scs, err := LoadScenarioDir("../scenarios")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := BuildModel(scs).JSON()
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		SuiteVersion int `json:"suiteVersion"`
		Scenarios    []struct {
			Name string `json:"name"`
		} `json:"scenarios"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("emitted model is not valid JSON: %v", err)
	}
	if decoded.SuiteVersion != ModelVersion {
		t.Errorf("suiteVersion = %d, want %d", decoded.SuiteVersion, ModelVersion)
	}
	if len(decoded.Scenarios) != 7 {
		t.Errorf("emitted %d scenarios, want 7", len(decoded.Scenarios))
	}
	if decoded.Scenarios[0].Name == "" {
		t.Error("scenario name missing in emit")
	}
}

func TestFixtureKey(t *testing.T) {
	if got := fixtureKey(Scenario{Name: "display", Data: "e2e-login"}); got != "e2e-login" {
		t.Errorf("fixtureKey = %q, want the data: key", got)
	}
	if got := fixtureKey(Scenario{Name: "display"}); got != "display" {
		t.Errorf("fixtureKey = %q, want the name fallback", got)
	}
}

func TestScenarioSchema(t *testing.T) {
	raw, err := ScenarioSchema()
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	// The generated schema is $ref-rooted: root -> $defs/ScenarioFile.
	var s struct {
		ID   string `json:"$id"`
		Ref  string `json:"$ref"`
		Defs map[string]struct {
			Properties map[string]interface{} `json:"properties"`
			Required   []string               `json:"required"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("schema is not valid JSON: %v", err)
	}
	if s.ID != SchemaID {
		t.Errorf("$id = %q, want %q", s.ID, SchemaID)
	}
	if s.Ref != "#/$defs/ScenarioFile" {
		t.Errorf("$ref = %q, want #/$defs/ScenarioFile", s.Ref)
	}

	file, ok := s.Defs["ScenarioFile"]
	if !ok {
		t.Fatalf("no ScenarioFile definition; have %v", keysOf(s.Defs))
	}
	if _, ok := file.Properties["scenarios"]; !ok {
		t.Errorf("ScenarioFile properties = %v, want 'scenarios'", keysOf(file.Properties))
	}

	// D10: the scenario shape in the schema must carry the labels map.
	scenario, ok := s.Defs["Scenario"]
	if !ok {
		t.Fatalf("no Scenario definition; have %v", keysOf(s.Defs))
	}
	for _, want := range []string{"scenario", "service", "labels", "steps"} {
		if _, ok := scenario.Properties[want]; !ok {
			t.Errorf("Scenario properties = %v, missing %q", keysOf(scenario.Properties), want)
		}
	}
	if _, ok := scenario.Properties["name"]; ok {
		t.Error("authoring schema must use `scenario`, not the JSON `name` key")
	}
	for _, want := range []string{"scenario", "steps"} {
		found := false
		for _, req := range scenario.Required {
			found = found || req == want
		}
		if !found {
			t.Errorf("Scenario required = %v, missing %q", scenario.Required, want)
		}
	}
	for _, req := range scenario.Required {
		if req == "service" {
			t.Error("service is set by RunScenarios; the parser does not require it in YAML")
		}
	}
}

func writeYAML(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.yml")
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func scenarioNames(scs []Scenario) []string {
	out := make([]string, len(scs))
	for i, sc := range scs {
		out[i] = sc.Name
	}
	return out
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func keysOf[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
