package products

import "github.com/denisaditya0/gokata/registry"

type Steps struct{ registry.Steps }

func init() {
	registry.RegisterServiceSteps("products", Steps{})
	registry.RegisterConditions("get-product", "success", "not-found")
	registry.RegisterConditions("search-products", "success", "no-results")
}
