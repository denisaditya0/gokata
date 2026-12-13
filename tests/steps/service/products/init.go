package products

import "github.com/denisaditya0/gokata/registry"

type Steps struct{ registry.Steps }

func init() { registry.RegisterServiceSteps("products", Steps{}) }
