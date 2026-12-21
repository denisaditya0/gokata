package openapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/denisaditya0/gokata/suite"
)

func writeTemp(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "scenarios.yml")
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

const specYAML = `
openapi: 3.0.0
paths:
  /posts:
    get:
      operationId: list-posts
      summary: List posts
      responses: {"200": {description: ok}}
    post:
      summary: Create post
      responses: {"201": {description: created}}
  /posts/{id}:
    get:
      operationId: get-post
      responses: {"404": {description: missing}}
    delete:
      operationId: delete-post
      responses: {"204": {description: gone}}
parameters:
  - name: ignored
`

func loadSpec(t *testing.T) Spec {
	t.Helper()
	spec, err := Load([]byte(specYAML))
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

func TestLoadOrdersOperationsAndDerivesEndpoints(t *testing.T) {
	spec := loadSpec(t)
	if len(spec.Operations) != 4 {
		t.Fatalf("operations = %d, want 4", len(spec.Operations))
	}
	if spec.Operations[0].Endpoint != "list-posts" || spec.Operations[0].Method != "GET" {
		t.Errorf("first = %+v", spec.Operations[0])
	}
	if spec.Operations[1].Endpoint != "post-posts" || spec.Operations[1].Name != "Create post" {
		t.Errorf("derived = %+v", spec.Operations[1])
	}
	if spec.Operations[3].Endpoint != "get-post" {
		t.Errorf("last = %+v", spec.Operations[3])
	}
	if spec.Operations[1].Condition != "success" || spec.Operations[3].Condition != "" {
		t.Errorf("conditions = %q/%q", spec.Operations[1].Condition, spec.Operations[3].Condition)
	}
}

func TestBuildScaffoldsOnlyKnownEndpoints(t *testing.T) {
	spec := loadSpec(t)
	known := map[string]bool{"list-posts": true, "delete-post": true, "post-posts": true}
	scenarios, findings := Build(spec.Operations, "demo", func(endpoint string) bool { return known[endpoint] })
	if len(scenarios) != 3 {
		t.Fatalf("scenarios = %d, want 3", len(scenarios))
	}
	for _, scenario := range scenarios {
		if scenario.Service != "demo" || len(scenario.Steps) != 1 || scenario.Steps[0].Condition != "success" {
			t.Errorf("scenario = %+v", scenario)
		}
	}
	if len(findings) != 1 || !strings.Contains(findings[0], "no 2xx response") {
		t.Errorf("findings = %v", findings)
	}

	scenarios, findings = Build(spec.Operations, "demo", func(string) bool { return false })
	if len(scenarios) != 3 {
		t.Errorf("unknown endpoints must still scaffold: %d scenarios", len(scenarios))
	}
	if len(findings) != 4 {
		t.Errorf("unknown registry findings = %v", findings)
	}
}

func TestBuildKeepsNamesUnique(t *testing.T) {
	operations := []Operation{
		{Method: "GET", Path: "/a", Endpoint: "a", Name: "Same", Condition: "success"},
		{Method: "GET", Path: "/b", Endpoint: "b", Name: "Same", Condition: "success"},
	}
	scenarios, _ := Build(operations, "demo", func(string) bool { return true })
	if len(scenarios) != 2 || scenarios[0].Name != "Same" || scenarios[1].Name != "Same (2)" {
		t.Errorf("names = %q, %q", scenarios[0].Name, scenarios[1].Name)
	}
}

func TestMarshalRoundTripsThroughTheParser(t *testing.T) {
	spec := loadSpec(t)
	scenarios, _ := Build(spec.Operations, "demo", func(string) bool { return true })
	data, err := Marshal(scenarios)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := suite.LoadScenarioFile(writeTemp(t, data))
	if err != nil {
		t.Fatalf("generated YAML does not parse: %v\n%s", err, data)
	}
	if len(parsed) != 3 || parsed[0].Steps[0].Endpoint == "" {
		t.Errorf("parsed = %+v", parsed)
	}
}

func TestLoadRejectsDocumentWithoutOperations(t *testing.T) {
	if _, err := Load([]byte("openapi: 3.0.0\npaths: {}\n")); err == nil {
		t.Error("empty paths accepted")
	}
	if _, err := Load([]byte("openapi: 3.0.0\npaths:\n  /x: {parameters: []}\n")); err == nil {
		t.Error("paths without operations accepted")
	}
}
