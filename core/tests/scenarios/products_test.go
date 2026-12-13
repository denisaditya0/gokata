package features_test

import (
	. "github.com/onsi/ginkgo/v2"
	"github.com/user/gokata/core/tests/support"
)

var _ = Describe("Products", Label(support.Products), func() {

	support.RunScenarios(support.Products, []support.S{
		{
			Name:    `Get product by ID`,
			Env:     []string{support.SIT, support.Staging},
			Project: []string{"PROJ-123"},
			Steps: []support.Step{
				{Endpoint: "get-product", Service: "products", Condition: "success"},
			},
		},
		{
			Name: `Get product not found`,
			Env:  []string{support.SIT, support.Staging},
			Steps: []support.Step{
				{Endpoint: "get-product", Service: "products", Condition: "not-found"},
			},
		},
		{
			Name:    `Search products`,
			Env:     []string{support.SIT, support.Staging, support.Sanity},
			Project: []string{"PROJ-456"},
			Steps: []support.Step{
				{Endpoint: "search-products", Service: "products", Condition: "success"},
			},
		},
		{
			Name:    `Search products no results`,
			Env:     []string{support.SIT},
			Project: []string{"PROJ-456"},
			Steps: []support.Step{
				{Endpoint: "search-products", Service: "products", Condition: "no-results"},
			},
		},
		{
			Name:    `E2E: Login then get product`,
			Env:     []string{support.SIT, support.Staging},
			Project: []string{"PROJ-123"},
			Steps: []support.Step{
				{Endpoint: "login", Service: "auth", Condition: "success"},
				{Endpoint: "get-product", Service: "products", Condition: "success"},
			},
		},
	})
})
