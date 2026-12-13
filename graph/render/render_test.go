package render

import (
	"strings"
	"testing"

	"github.com/denisaditya0/gokata/graph"
	"github.com/denisaditya0/gokata/suite"
)

func testJourney() graph.Journey {
	return graph.BuildJourney(suite.Model{
		SuiteVersion: suite.ModelVersion,
		Scenarios: []suite.Scenario{
			{Name: "Login", Service: "auth", Labels: map[string][]string{"stage": {"sit"}},
				Steps: []suite.Step{{Endpoint: "login", Service: "auth", Condition: "success"}}},
			{Name: `E2E "login" (then product)`, Service: "products",
				Steps: []suite.Step{
					{Endpoint: "login", Service: "auth", Condition: "success"},
					{Endpoint: "get-product", Service: "products", Condition: "success"},
				}},
		},
	})
}

func TestJourneyMermaidShape(t *testing.T) {
	got := JourneyMermaid(testJourney())

	for _, want := range []string{
		"flowchart TD",
		`n_auth_login_success["login/success"]`, // shared node emitted once
		`start_Login(["Login <br/> auth sit"])`,
		`start_Login -->|Login| n_auth_login_success`,
		`n_auth_login_success --> n_products_get_product_success`,
		"%% service: auth, products",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("mermaid output missing %q:\n%s", want, got)
		}
	}

	if strings.Count(got, `["login/success"]`) != 1 {
		t.Errorf("shared node must be defined once:\n%s", got)
	}
	if strings.Contains(got, "%% project:") || strings.Contains(got, "%% env:") {
		t.Errorf("empty buckets must be omitted:\n%s", got)
	}
	// Quotes and parentheses would break the mermaid label syntax.
	if strings.Contains(got, `"login"`) || strings.Contains(got, `(then product)`) {
		t.Errorf("scenario name not escaped:\n%s", got)
	}
}

func TestJourneyMermaidEscapesLabels(t *testing.T) {
	j := graph.BuildJourney(suite.Model{Scenarios: []suite.Scenario{{
		Name:    "line one\nline two \\ with \"quotes\" and (parens)",
		Service: "auth",
		Steps:   []suite.Step{{Endpoint: "login", Service: "auth", Condition: "success"}},
	}}})
	got := JourneyMermaid(j)

	if strings.Contains(got, "one\nline") || strings.Contains(got, `"quotes"`) || strings.Contains(got, "(parens)") {
		t.Errorf("label not escaped:\n%s", got)
	}
	if !strings.Contains(got, "line one line two") {
		t.Errorf("newline should become a space:\n%s", got)
	}
}

func TestJourneyJSONIsDeterministicAndRedacted(t *testing.T) {
	j := graph.BuildJourney(suite.Model{
		SuiteVersion: suite.ModelVersion,
		Keywords: []suite.Keyword{{
			Service: "auth", Endpoint: "login",
			Branches: []suite.Branch{{Condition: "success", Asserts: []suite.Assert{{
				Kind: "field", Path: "body",
				Expected: map[string]any{"token": "abc123", "user": "denis"},
			}}}},
		}},
		Scenarios: []suite.Scenario{{
			Name: "Login", Service: "auth",
			Steps: []suite.Step{{Endpoint: "login", Service: "auth", Condition: "success"}},
		}},
	})

	first, err := JourneyJSON(j)
	if err != nil {
		t.Fatalf("JourneyJSON: %v", err)
	}
	second, err := JourneyJSON(j)
	if err != nil {
		t.Fatalf("JourneyJSON: %v", err)
	}
	if string(first) != string(second) {
		t.Error("JourneyJSON is not deterministic")
	}
	got := string(first)
	if strings.Contains(got, "abc123") {
		t.Errorf("secret leaked into journey json: %s", got)
	}
	if !strings.Contains(got, `"token": "***"`) || !strings.Contains(got, `"user": "denis"`) {
		t.Errorf("expected token masked and user kept: %s", got)
	}
}
