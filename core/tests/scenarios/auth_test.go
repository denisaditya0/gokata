package features_test

import (
	. "github.com/onsi/ginkgo/v2"
	"github.com/user/gokata/core/tests/support"
)

var _ = Describe("Auth", Label(support.Auth), func() {

	support.RunScenarios(support.Auth, []support.S{
		{
			Name:    `Login with valid credentials`,
			Env:     []string{support.SIT, support.Staging},
			Project: []string{"PROJ-123"},
			Steps: []support.Step{
				{Endpoint: "login", Service: "auth", Condition: "success"},
			},
		},
		{
			Name:    `Login with invalid credentials`,
			Env:     []string{support.SIT, support.Staging},
			Project: []string{"PROJ-123"},
			Steps: []support.Step{
				{Endpoint: "login", Service: "auth", Condition: "invalid-credentials"},
			},
		},
	})
})
