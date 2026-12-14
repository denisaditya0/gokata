package render

import (
	"strings"
	"testing"

	"github.com/denisaditya0/gokata/graph"
	"github.com/denisaditya0/gokata/suite"
)

func TestDataflowMermaidShape(t *testing.T) {
	d := graph.BuildDataflow(suite.Model{Scenarios: []suite.Scenario{{
		Name: "E2E", Service: "products",
		Steps: []suite.Step{
			{Service: "auth", Endpoint: "login", Condition: "success", Produces: []string{"token"}},
			{Service: "products", Endpoint: "get-product", Condition: "success", Requires: []string{"token"}},
		},
	}}})
	got := DataflowMermaid(d)

	for _, want := range []string{
		"flowchart LR",
		"key_token[(token)]",
		`n_auth_login["auth/login"]`,
		`n_products_get_product["products/get-product"]`,
		"n_auth_login --> key_token",
		"key_token --> n_products_get_product",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("dataflow diagram missing %q:\n%s", want, got)
		}
	}
}

func TestDataflowMermaidEmptyModel(t *testing.T) {
	got := DataflowMermaid(graph.Dataflow{})
	if !strings.Contains(got, "no captured context keys") {
		t.Errorf("empty diagram = %q", got)
	}
}

func TestCoverageMarkdownShape(t *testing.T) {
	m := suite.Model{Keywords: []suite.Keyword{{
		Service: "auth", Endpoint: "unused", Conditions: []string{"success"},
		Branches: []suite.Branch{{Condition: "success"}},
		Produces: []string{"orphan"},
	}}}
	got := CoverageMarkdown(graph.BuildCoverage(m))

	for _, want := range []string{
		"## Keywords (K002)", "| auth | unused | no |",
		"## Conditions (K008)", "| auth | unused | success | no |",
		"## Context keys (K003)", "| orphan | auth/unused |  | no |",
		"Unused keywords: 1 · unreferenced conditions: 1 · unconsumed keys: 1",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("coverage missing %q:\n%s", want, got)
		}
	}
}

func TestCoverageMarkdownEscapesCells(t *testing.T) {
	c := graph.Coverage{Keywords: []graph.KeywordCoverage{{Service: "a|b", Endpoint: "x\ny"}}}
	got := CoverageMarkdown(c)
	if !strings.Contains(got, `a\|b`) || strings.Contains(got, "x\ny") {
		t.Errorf("cell not escaped:\n%s", got)
	}
}
