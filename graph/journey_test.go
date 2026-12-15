package graph

import (
	"reflect"
	"testing"

	"github.com/denisaditya0/gokata/suite"
)

func testModel() suite.Model {
	return suite.Model{
		SuiteVersion: suite.ModelVersion,
		Scenarios: []suite.Scenario{
			{
				Name: "Login", Service: "auth", Labels: map[string][]string{"stage": {"sit"}},
				Steps: []suite.Step{{Endpoint: "login", Service: "auth", Condition: "success"}},
			},
			{
				Name: "E2E: login then get product", Service: "products",
				Steps: []suite.Step{
					{Endpoint: "login", Service: "auth", Condition: "success", Produces: []string{"token"}},
					{Endpoint: "get-product", Service: "products", Condition: "success", Requires: []string{"token"}},
				},
				Deps: []suite.Dep{{From: "login", To: "get-product", Key: "token"}},
			},
		},
		Keywords: []suite.Keyword{{
			Service: "auth", Endpoint: "login",
			Asserts:  []suite.Assert{{Kind: "status", Expected: 200, Desc: "any condition"}},
			Branches: []suite.Branch{{Condition: "success", Asserts: []suite.Assert{{Kind: "status", Expected: 200, Desc: "status is 200"}}}},
		}},
	}
}

func TestBuildJourneyNodesEdgesAndDeps(t *testing.T) {
	j := BuildJourney(testModel())

	if len(j.Scenarios) != 2 {
		t.Fatalf("scenarios = %d, want 2", len(j.Scenarios))
	}
	// login/success is shared by both scenarios.
	if len(j.Nodes) != 2 {
		t.Fatalf("nodes = %+v, want 2 shared nodes", j.Nodes)
	}
	if !j.Scenarios[1].Journey {
		t.Error("E2E scenario should be a journey (two services)")
	}
	if j.Scenarios[0].Journey {
		t.Error("single-service scenario should not be a journey")
	}
	if len(j.Edges) != 3 {
		t.Fatalf("edges = %+v, want 3 (1 + 2)", j.Edges)
	}
	cross := j.Edges[2]
	if !cross.Cross {
		t.Errorf("auth -> products edge should cross services: %+v", cross)
	}
	if j.Edges[0].Cross {
		t.Errorf("entry -> first step must never be a cross edge: %+v", j.Edges[0])
	}

	e2e := j.Scenarios[1]
	if len(e2e.Deps) != 1 || e2e.Deps[0] != (Dep{From: "login", To: "get-product", Key: "token"}) {
		t.Errorf("deps = %+v", e2e.Deps)
	}
	if !reflect.DeepEqual(e2e.Services, []string{"auth", "products"}) {
		t.Errorf("services = %v", e2e.Services)
	}
	if !reflect.DeepEqual(j.Scenarios[0].Labels, []string{"auth", "sit"}) {
		t.Errorf("labels = %v, want flattened [auth sit]", j.Scenarios[0].Labels)
	}
	if !reflect.DeepEqual(j.Scenarios[0].LabelGroups, map[string][]string{"stage": {"sit"}}) {
		t.Errorf("labelGroups = %v, want stage:[sit]", j.Scenarios[0].LabelGroups)
	}
}

func TestBuildJourneyPicksBranchAsserts(t *testing.T) {
	j := BuildJourney(testModel())
	login := j.Scenarios[0].Steps[0]
	if len(login.Asserts) != 1 || login.Asserts[0].Desc != "status is 200" {
		t.Errorf("asserts = %+v, want the success-branch assert", login.Asserts)
	}
	if login.Node != "n_auth_login_success" {
		t.Errorf("node id = %q", login.Node)
	}
}

func TestBuildJourneyEmptyLabelsAreArrays(t *testing.T) {
	j := BuildJourney(suite.Model{Scenarios: []suite.Scenario{{
		Name: "No labels", Service: "auth",
		Steps: []suite.Step{{Endpoint: "login", Service: "auth", Condition: "success"}},
	}}})
	sc := j.Scenarios[0]
	if sc.Env == nil || sc.Project == nil {
		t.Errorf("env/project must be [] not null: env=%v project=%v", sc.Env, sc.Project)
	}
}

func TestBuildJourneyDeepClonesExpectedValues(t *testing.T) {
	m := suite.Model{
		Keywords: []suite.Keyword{{
			Service: "auth", Endpoint: "login",
			Branches: []suite.Branch{{Condition: "success", Asserts: []suite.Assert{{
				Kind: "field", Path: "body", Expected: map[string]any{"token": "abc"},
			}}}},
		}},
		Scenarios: []suite.Scenario{{
			Name: "Login", Service: "auth",
			Steps: []suite.Step{{Endpoint: "login", Service: "auth", Condition: "success"}},
		}},
	}
	j := BuildJourney(m)

	j.Scenarios[0].Steps[0].Asserts[0].Expected.(map[string]any)["token"] = "mutated"
	original := m.Keywords[0].Branches[0].Asserts[0].Expected.(map[string]any)["token"]
	if original != "abc" {
		t.Errorf("journey aliases the model's assert expected value: %v", original)
	}
}

func TestBuildJourneyDoesNotAliasModel(t *testing.T) {
	m := testModel()
	j := BuildJourney(m)

	j.Scenarios[1].Steps[0].Produces[0] = "mutated"
	j.Scenarios[1].Deps[0].Key = "mutated"

	if m.Scenarios[1].Steps[0].Produces[0] != "token" {
		t.Error("journey aliases the model's produces slice")
	}
	if m.Scenarios[1].Deps[0].Key != "token" {
		t.Error("journey aliases the model's deps slice")
	}
}
