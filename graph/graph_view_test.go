package graph

import (
	"reflect"
	"testing"

	"github.com/denisaditya0/gokata/suite"
)

func flowModel() suite.Model {
	return suite.Model{
		SuiteVersion: suite.ModelVersion,
		Scenarios: []suite.Scenario{
			{
				Name: "Login", Service: "auth",
				Steps: []suite.Step{{Service: "auth", Endpoint: "login", Condition: "success", Produces: []string{"token"}}},
			},
			{
				Name: "E2E", Service: "products",
				Steps: []suite.Step{
					{Service: "auth", Endpoint: "login", Condition: "success", Produces: []string{"token"}},
					{Service: "products", Endpoint: "get-product", Condition: "success", Requires: []string{"token"}},
				},
				Deps: []suite.Dep{{From: "login", To: "get-product", Key: "token"}},
			},
		},
		Keywords: []suite.Keyword{
			{Service: "auth", Endpoint: "login", Produces: []string{"token", "orphan"}},
			{Service: "products", Endpoint: "get-product", Requires: []string{"token"}},
		},
	}
}

func TestBuildDataflowKeysUsesAndEdges(t *testing.T) {
	d := BuildDataflow(flowModel())

	if len(d.Keys) != 2 || d.Keys[0].Key != "orphan" || d.Keys[1].Key != "token" {
		t.Fatalf("keys = %+v, want sorted [orphan token]", d.Keys)
	}
	orphan, token := d.Keys[0], d.Keys[1]
	if orphan.Consumed || len(orphan.Consumers) != 0 {
		t.Errorf("orphan key = %+v, want no readers (K003)", orphan)
	}
	if !token.Consumed || len(token.Producers) < 2 || len(token.Consumers) < 1 {
		t.Errorf("token = %+v, want writers and a reader", token)
	}
	if token.Producers[0].ID != "n_auth_login" || token.Consumers[0].ID != "n_products_get_product" {
		t.Errorf("uses = %+v / %+v", token.Producers, token.Consumers)
	}
	if len(d.Edges) != 1 || !reflect.DeepEqual(d.Edges[0], FlowEdge{From: "login", To: "get-product", Key: "token", Scenario: "E2E"}) {
		t.Errorf("edges = %+v", d.Edges)
	}
}

func TestBuildDataflowKeepsSameEndpointInTwoServices(t *testing.T) {
	m := suite.Model{
		SuiteVersion: suite.ModelVersion,
		Scenarios: []suite.Scenario{{
			Name: "E2E",
			Steps: []suite.Step{
				{Service: "user", Endpoint: "get-user", Condition: "success"},
				{Service: "admin", Endpoint: "get-user", Condition: "success"},
			},
			Deps: []suite.Dep{
				{From: "get-user", To: "get-user", Key: "token", FromService: "user", ToService: "admin"},
				{From: "get-user", To: "get-user", Key: "token", FromService: "admin", ToService: "user"},
			},
		}},
	}
	d := BuildDataflow(m)
	if len(d.Edges) != 2 {
		t.Fatalf("edges = %+v, want one per service pair", d.Edges)
	}
	if d.Edges[0].FromService == d.Edges[1].FromService {
		t.Errorf("edges lost their service: %+v", d.Edges)
	}
}

func TestBuildDataflowEmptyModel(t *testing.T) {
	d := BuildDataflow(suite.Model{})
	if len(d.Keys) != 0 || len(d.Edges) != 0 {
		t.Errorf("empty model produced %+v", d)
	}
}

func TestBuildCoverageCounts(t *testing.T) {
	c := BuildCoverage(flowModel())

	if len(c.Keywords) != 2 || c.UnusedKeywords != 0 {
		t.Errorf("keywords = %+v, unused = %d", c.Keywords, c.UnusedKeywords)
	}
	if c.UnconsumedKeys != 1 {
		t.Errorf("unconsumed keys = %d, want 1 (orphan)", c.UnconsumedKeys)
	}
	orphan := c.Keys[0]
	if orphan.Key != "orphan" || orphan.Covered || len(orphan.Producers) != 1 {
		t.Errorf("orphan coverage = %+v", orphan)
	}
	token := c.Keys[1]
	if !token.Covered || !reflect.DeepEqual(token.Producers, []string{"auth/login"}) ||
		!reflect.DeepEqual(token.Consumers, []string{"products/get-product"}) {
		t.Errorf("token coverage = %+v", token)
	}
}

func TestBuildCoverageUnreferencedKeywordAndCondition(t *testing.T) {
	m := suite.Model{Keywords: []suite.Keyword{{
		Service: "auth", Endpoint: "unused",
		Conditions: []string{"success", "never-used"},
		Branches:   []suite.Branch{{Condition: "success"}, {Condition: "never-used"}},
	}}}
	c := BuildCoverage(m)

	if c.UnusedKeywords != 1 || c.UnreferencedConditions != 2 {
		t.Errorf("unused keyword = %d, unreferenced conditions = %d, want 1 and 2",
			c.UnusedKeywords, c.UnreferencedConditions)
	}
}
