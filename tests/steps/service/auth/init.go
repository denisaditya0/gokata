package auth

import "github.com/denisaditya0/gokata/registry"

type Steps struct{ registry.Steps }

func init() {
	registry.RegisterServiceSteps("auth", Steps{})
	registry.RegisterConditions("login", "success", "invalid-credentials")
}
