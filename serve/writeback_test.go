package serve

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/suite"
)

func TestScenarioListRedactsSecrets(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	model := suite.BuildModel([]suite.Scenario{{
		Name: "Login", Service: "auth",
		Labels: map[string][]string{"token": {"abc123"}},
	}})
	rec := request(t, New(st, model).Handler(), "GET", "/v1/scenarios", "")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || strings.Contains(body, "abc123") || !strings.Contains(body, "***") {
		t.Errorf("scenario list must be redacted: %d %s", rec.Code, body)
	}
}

func writebackServer(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	st, err := store.NewFS(filepath.Join(root, "store"))
	if err != nil {
		t.Fatal(err)
	}
	steps, err := filepath.Abs("../tests/steps")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "scenarios")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	s := New(st, suite.Model{SuiteVersion: suite.ModelVersion})
	s.ScenariosDir = dir
	s.StepsDir = steps
	s.ConfigPath = "../gokata.yml"
	return s, dir
}

func TestScenarioWriteBackRejectedInGoMode(t *testing.T) {
	s, _ := writebackServer(t)
	cfgPath := filepath.Join(t.TempDir(), "gokata.yml")
	if err := os.WriteFile(cfgPath, []byte("authoring:\n  source: go\n"), 0644); err != nil {
		t.Fatal(err)
	}
	s.ConfigPath = cfgPath
	body := `{"file":"smoke.yml","yaml":"scenarios: []"}`
	rec := request(t, s.Handler(), "POST", "/v1/scenarios", body)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "YAML authoring") {
		t.Errorf("go-mode write-back = %d %s", rec.Code, rec.Body.String())
	}
}

func TestScenarioWriteBack(t *testing.T) {
	s, dir := writebackServer(t)
	const body = `scenarios:
  - scenario: Login with valid credentials
    service: auth
    labels:
      stage: [sit]
    steps:
      - {endpoint: login, service: auth, condition: success}
`
	payload := `{"file":"auth.yml","yaml":` + mustJSON(t, body) + `}`
	rec := request(t, s.Handler(), "POST", "/v1/scenarios", payload)
	if rec.Code != 200 {
		t.Fatalf("valid write = %d %s", rec.Code, rec.Body.String())
	}
	data, err := os.ReadFile(filepath.Join(dir, "auth.yml"))
	if err != nil || string(data) != body {
		t.Fatalf("written file = %q, %v", data, err)
	}

	// A rejected write must leave the existing file untouched.
	dupYAML := "scenarios:\n  - scenario: Same\n    service: auth\n    steps:\n      - {endpoint: login, service: auth, condition: success}\n  - scenario: Same\n    service: auth\n    steps:\n      - {endpoint: login, service: auth, condition: success}\n"
	for _, tc := range []struct {
		name, payload string
		want          int
	}{
		{"bad yaml", `{"file":"auth.yml","yaml":"scenarios: ["}`, http.StatusBadRequest},
		{"traversal", `{"file":"../escape.yml","yaml":"scenarios: []"}`, http.StatusBadRequest},
		{"validation error", `{"file":"auth.yml","yaml":"scenarios:\n - scenario: Bad\n   service: auth\n   steps: []\n"}`, http.StatusBadRequest},
		{"duplicate name", `{"file":"auth.yml","yaml":` + mustJSON(t, dupYAML) + `}`, http.StatusConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := request(t, s.Handler(), "POST", "/v1/scenarios", tc.payload)
			if rec.Code != tc.want {
				t.Fatalf("write = %d %s", rec.Code, rec.Body.String())
			}
			data, err := os.ReadFile(filepath.Join(dir, "auth.yml"))
			if err != nil || string(data) != body {
				t.Fatalf("file changed on rejected write: %q, %v", data, err)
			}
		})
	}
}

func TestScenarioListAlias(t *testing.T) {
	s, _ := writebackServer(t)
	s.Model = suite.BuildModel([]suite.Scenario{{Name: "Login", Service: "auth"}})
	rec := request(t, s.Handler(), "GET", "/v1/scenarios", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Login") {
		t.Fatalf("scenarios = %d %s", rec.Code, rec.Body.String())
	}
}

func mustJSON(t *testing.T, s string) string {
	t.Helper()
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
