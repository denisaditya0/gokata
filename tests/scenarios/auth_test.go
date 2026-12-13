package features_test

import (
	"github.com/denisaditya0/gokata/suite"
	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("Auth", Label(suite.Auth), func() {

	suite.RunScenarios(suite.Auth, []suite.S{
		{
			Name:    `Login with valid credentials`,
			Env:     []string{suite.SIT, suite.Staging},
			Project: []string{"PROJ-123"},
			Steps: []suite.Step{
				{Endpoint: "login", Service: "auth", Condition: "success"},
			},
		},
		{
			Name:    `Login with invalid credentials`,
			Env:     []string{suite.SIT, suite.Staging},
			Project: []string{"PROJ-123"},
			Steps: []suite.Step{
				{Endpoint: "login", Service: "auth", Condition: "invalid-credentials"},
			},
		},
	})
})
