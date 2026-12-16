package suite

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadScenarioGoDirExtractsRegistrations(t *testing.T) {
	dir := t.TempDir()
	body := `package features_test

import (
	"github.com/denisaditya0/gokata/suite"
	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("auth", func() {
	suite.RunScenarios("auth", []suite.Scenario{
		{
			Name: "Login", Data: "login", Serial: true,
			Labels: map[string][]string{"stage": {"sit"}},
			Steps: []suite.Step{{Endpoint: "login", Service: "auth", Condition: "success"}},
		},
	})
})
`
	if err := os.WriteFile(filepath.Join(dir, "auth_test.go"), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	scenarios, err := LoadScenarioGoDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(scenarios) != 1 {
		t.Fatalf("scenarios = %+v", scenarios)
	}
	sc := scenarios[0]
	if sc.Name != "Login" || sc.Service != "auth" || sc.Data != "login" || !sc.Serial ||
		sc.Labels["stage"][0] != "sit" || len(sc.Steps) != 1 ||
		sc.Steps[0].Endpoint != "login" || sc.Steps[0].Condition != "success" {
		t.Errorf("scenario = %+v", sc)
	}
	if _, err := LoadScenarioGoDir(filepath.Join(dir, "missing")); err == nil {
		t.Error("missing Go scenario directory must fail")
	}
}

func TestLoadScenarioGoDirFromVariable(t *testing.T) {
	dir := t.TempDir()
	body := `package features_test

import (
	"github.com/denisaditya0/gokata/suite"
	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("auth", func() {
	scenarios := []suite.Scenario{{Name: "Login", Data: "login"}}
	suite.RunScenarios("auth", scenarios)
})
`
	if err := os.WriteFile(filepath.Join(dir, "auth_test.go"), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	scenarios, err := LoadScenarioGoDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(scenarios) != 1 || scenarios[0].Name != "Login" || scenarios[0].Service != "auth" {
		t.Errorf("scenarios = %+v", scenarios)
	}
}
