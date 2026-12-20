package features_test

import (
	"github.com/denisaditya0/gokata/suite"
	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("Products", Label("products"), func() {

	suite.RunScenarios("products", []suite.Scenario{
		{
			Name: "Get product by ID",
			Labels: map[string][]string{
				"stage":  {"sit", "staging"},
				"ticket": {"PROJ-123"},
			},
			Steps: []suite.Step{
				{Endpoint: "get-product", Service: "products", Condition: "success"},
			},
		},
		{
			Name: "Get product not found",
			Labels: map[string][]string{
				"stage": {"sit", "staging"},
			},
			Steps: []suite.Step{
				{Endpoint: "get-product", Service: "products", Condition: "not-found"},
			},
		},
		{
			Name: "Search products",
			Labels: map[string][]string{
				"stage":  {"sit", "staging", "sanity"},
				"ticket": {"PROJ-456"},
			},
			Steps: []suite.Step{
				{Endpoint: "search-products", Service: "products", Condition: "success"},
			},
		},
		{
			Name: "Search products no results",
			Labels: map[string][]string{
				"stage":  {"sit"},
				"ticket": {"PROJ-456"},
			},
			Steps: []suite.Step{
				{Endpoint: "search-products", Service: "products", Condition: "no-results"},
			},
		},
		{
			Name: "E2E: Login then get product",
			Labels: map[string][]string{
				"stage":  {"sit", "staging"},
				"ticket": {"PROJ-123"},
			},
			Steps: []suite.Step{
				{Endpoint: "login", Service: "auth", Condition: "success"},
				{Endpoint: "get-product", Service: "products", Condition: "success"},
			},
		},
	})
})
