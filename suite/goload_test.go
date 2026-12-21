package suite

import (
	"os"
	"path/filepath"
	"strings"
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
			Name: "Login", Data: "login", Serial: true, Ordered: true,
			Labels: map[string][]string{"stage": {"sit"}},
			Before: []suite.Step{{Endpoint: "prep", Service: "auth", Condition: "ok"}},
			Steps:  []suite.Step{{Endpoint: "login", Service: "auth", Condition: "success"}},
			After:  []suite.Step{{Endpoint: "cleanup", Service: "auth", Condition: "ok"}},
			Defer:  []suite.Step{{Endpoint: "logout", Service: "auth", Condition: "ok"}},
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
	if sc.Name != "Login" || sc.Service != "auth" || sc.Data != "login" || !sc.Serial || !sc.Ordered ||
		sc.Labels["stage"][0] != "sit" || len(sc.Before) != 1 || len(sc.Steps) != 1 ||
		len(sc.After) != 1 || len(sc.Defer) != 1 ||
		sc.Before[0].Endpoint != "prep" || sc.Steps[0].Endpoint != "login" ||
		sc.After[0].Endpoint != "cleanup" || sc.Defer[0].Endpoint != "logout" {
		t.Errorf("scenario = %+v", sc)
	}
	if _, err := LoadScenarioGoDir(filepath.Join(dir, "missing")); err == nil {
		t.Error("missing Go scenario directory must fail")
	}
}

func TestLoadScenarioGoDirResolvesVariablesAcrossFiles(t *testing.T) {
	dir := t.TempDir()
	// a_* sorts before z_*, which is exactly the order that used to drop the
	// scenario before the variable was collected.
	caller := `package features_test

import (
	"github.com/denisaditya0/gokata/suite"
	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("auth", func() {
	suite.RunScenarios("auth", shared)
})
`
	declarer := `package features_test

import "github.com/denisaditya0/gokata/suite"

var shared = []suite.Scenario{{Name: "Login", Data: "login"}}
`
	if err := os.WriteFile(filepath.Join(dir, "a_caller_test.go"), []byte(caller), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "z_shared_test.go"), []byte(declarer), 0644); err != nil {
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

func TestLoadScenarioGoDirRejectsUnresolvedVariable(t *testing.T) {
	dir := t.TempDir()
	body := `package features_test

import (
	"github.com/denisaditya0/gokata/suite"
	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("auth", func() {
	suite.RunScenarios("auth", missing)
})
`
	if err := os.WriteFile(filepath.Join(dir, "auth_test.go"), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadScenarioGoDir(dir)
	if err == nil {
		t.Fatal("unresolved scenario variable must fail")
	}
	for _, want := range []string{"no scenario list named missing", "auth_test.go"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
}

func TestLoadScenarioGoDirSetsServicePerRegistration(t *testing.T) {
	dir := t.TempDir()
	body := `package features_test

import (
	"github.com/denisaditya0/gokata/suite"
	. "github.com/onsi/ginkgo/v2"
)

var shared = []suite.Scenario{{Name: "Login"}}

var _ = Describe("auth", func() {
	suite.RunScenarios("first", shared)
	suite.RunScenarios("second", shared)
})
`
	if err := os.WriteFile(filepath.Join(dir, "auth_test.go"), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	scenarios, err := LoadScenarioGoDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(scenarios) != 2 || scenarios[0].Service != "first" || scenarios[1].Service != "second" {
		t.Errorf("scenarios = %+v", scenarios)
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
