package graph

import (
	"reflect"
	"testing"

	"github.com/denisaditya0/gokata/suite"
)

func mindmapModel() suite.Model {
	return suite.Model{
		SuiteVersion: suite.ModelVersion,
		Keywords: []suite.Keyword{
			{
				Service: "auth", Endpoint: "login", Source: "login.go:19",
				Conditions: []string{"success", "invalid-credentials"},
				Asserts:    []suite.Assert{{Kind: "status", Expected: 200}},
				Requires:   []string{"username", "password"},
				Produces:   []string{"token"},
				Branches: []suite.Branch{
					{Condition: "success", Asserts: []suite.Assert{{Kind: "status", Desc: "status is 200"}}, Produces: []string{"token"}},
					{Condition: "invalid-credentials", Asserts: []suite.Assert{{Kind: "status", Desc: "status is 400"}}},
				},
			},
			{
				Service: "products", Endpoint: "get-product",
				Asserts:  []suite.Assert{{Kind: "status", Desc: "status is 200"}},
				Fixtures: []string{"zzz", "aaa"},
			},
		},
		Scenarios: []suite.Scenario{{
			Name: "E2E", Service: "products",
			Steps: []suite.Step{
				{Service: "auth", Endpoint: "login", Condition: "success", Produces: []string{"token"}},
				{Service: "products", Endpoint: "get-product", Condition: "success", Requires: []string{"token"}, Produces: []string{"title"}},
			},
		}},
	}
}

func findCondition(t *testing.T, mm Mindmap, service, endpoint, condition string) ConditionBranch {
	t.Helper()
	for _, s := range mm.Services {
		if s.Name != service {
			continue
		}
		for _, e := range s.Endpoints {
			if e.Name != endpoint {
				continue
			}
			for _, c := range e.Conditions {
				if c.Name == condition {
					return c
				}
			}
			t.Fatalf("condition %q not found under %s/%s: %+v", condition, service, endpoint, e.Conditions)
		}
		t.Fatalf("endpoint %s not found under %s", endpoint, service)
	}
	t.Fatalf("service %s not found in %+v", service, mm.Services)
	return ConditionBranch{}
}

func TestBuildMindmapTree(t *testing.T) {
	mm := BuildMindmap(mindmapModel())

	if mm.Name != "Suite" || len(mm.Services) != 2 {
		t.Fatalf("mindmap root = %q, services = %+v", mm.Name, mm.Services)
	}
	if mm.Services[0].Name != "auth" || mm.Services[1].Name != "products" {
		t.Errorf("services not sorted: %s, %s", mm.Services[0].Name, mm.Services[1].Name)
	}
	login := mm.Services[0].Endpoints[0]
	if login.Name != "login" || login.Source != "login.go:19" {
		t.Errorf("login endpoint = %+v", login)
	}
	if len(login.Conditions) != 2 || login.Conditions[0].Name != "invalid-credentials" {
		t.Errorf("conditions = %+v, want sorted", login.Conditions)
	}
}

func TestBuildMindmapConditionDetail(t *testing.T) {
	mm := BuildMindmap(mindmapModel())

	success := findCondition(t, mm, "auth", "login", "success")
	if len(success.Asserts) != 1 || success.Asserts[0].Desc != "status is 200" {
		t.Errorf("success asserts = %+v, want the branch assert", success.Asserts)
	}
	if !reflect.DeepEqual(success.Produces, []string{"token"}) {
		t.Errorf("success produces = %v", success.Produces)
	}
	// No branch for this condition: flat rollup is the fallback.
	invalid := findCondition(t, mm, "auth", "login", "invalid-credentials")
	if !reflect.DeepEqual(invalid.Requires, []string{"password", "username"}) {
		t.Errorf("invalid requires = %v, want sorted flat rollup", invalid.Requires)
	}

	// No conditions/branches at all: scenarios supply the condition and data.
	get := findCondition(t, mm, "products", "get-product", "success")
	if !reflect.DeepEqual(get.Requires, []string{"token"}) || !reflect.DeepEqual(get.Produces, []string{"title"}) {
		t.Errorf("get-product detail = %+v, want scenario dataflow", get)
	}
}

func TestBuildMindmapDoesNotAliasModel(t *testing.T) {
	m := mindmapModel()
	mm := BuildMindmap(m)

	findCondition(t, mm, "products", "get-product", "success").Requires[0] = "mutated"
	findCondition(t, mm, "auth", "login", "success").Asserts[0].Desc = "mutated"
	findCondition(t, mm, "products", "get-product", "success").Fixtures[0] = "mutated"

	if m.Scenarios[0].Steps[1].Requires[0] != "token" {
		t.Error("mindmap aliases scenario dataflow")
	}
	if m.Keywords[0].Asserts[0].Desc != "" {
		t.Error("mindmap aliases keyword asserts")
	}
	if m.Keywords[1].Fixtures[0] != "zzz" {
		t.Errorf("mindmap aliases and sorts the model's fixtures: %v", m.Keywords[1].Fixtures)
	}
}

func TestBuildMindmapDefaultCondition(t *testing.T) {
	mm := BuildMindmap(suite.Model{Keywords: []suite.Keyword{{Service: "auth", Endpoint: "login"}}})
	c := findCondition(t, mm, "auth", "login", "default")
	if len(c.Asserts) != 0 {
		t.Errorf("default condition = %+v", c)
	}
}
