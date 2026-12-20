package features_test

import (
	"github.com/denisaditya0/gokata/suite"
	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("Auth", Label("auth"), func() {

	suite.RunScenarios("auth", []suite.Scenario{
		{
			Name: "Login with valid credentials",
			Labels: map[string][]string{
				"stage":  {"sit", "staging"},
				"ticket": {"PROJ-123"},
			},
			Steps: []suite.Step{
				{Endpoint: "login", Service: "auth", Condition: "success"},
			},
		},
		{
			Name: "Login with invalid credentials",
			Labels: map[string][]string{
				"stage":  {"sit", "staging"},
				"ticket": {"PROJ-123"},
			},
			Steps: []suite.Step{
				{Endpoint: "login", Service: "auth", Condition: "invalid-credentials"},
			},
		},
	})
})
