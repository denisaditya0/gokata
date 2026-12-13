package features_test

import (
	"github.com/denisaditya0/gokata/suite"
	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("Products", Label(suite.Products), func() {

	suite.RunScenarios(suite.Products, []suite.S{
		{
			Name:    `Get product by ID`,
			Env:     []string{suite.SIT, suite.Staging},
			Project: []string{"PROJ-123"},
			Steps: []suite.Step{
				{Endpoint: "get-product", Service: "products", Condition: "success"},
			},
		},
		{
			Name: `Get product not found`,
			Env:  []string{suite.SIT, suite.Staging},
			Steps: []suite.Step{
				{Endpoint: "get-product", Service: "products", Condition: "not-found"},
			},
		},
		{
			Name:    `Search products`,
			Env:     []string{suite.SIT, suite.Staging, suite.Sanity},
			Project: []string{"PROJ-456"},
			Steps: []suite.Step{
				{Endpoint: "search-products", Service: "products", Condition: "success"},
			},
		},
		{
			Name:    `Search products no results`,
			Env:     []string{suite.SIT},
			Project: []string{"PROJ-456"},
			Steps: []suite.Step{
				{Endpoint: "search-products", Service: "products", Condition: "no-results"},
			},
		},
		{
			Name:    `E2E: Login then get product`,
			Env:     []string{suite.SIT, suite.Staging},
			Project: []string{"PROJ-123"},
			Steps: []suite.Step{
				{Endpoint: "login", Service: "auth", Condition: "success"},
				{Endpoint: "get-product", Service: "products", Condition: "success"},
			},
		},
	})
})
