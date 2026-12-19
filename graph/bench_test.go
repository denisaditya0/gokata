package graph

import (
	"fmt"
	"testing"

	"github.com/denisaditya0/gokata/suite"
)

func benchModel() suite.Model {
	services := []string{"auth", "products", "cart", "orders"}
	scenarios := make([]suite.Scenario, 100)
	for i := range scenarios {
		service := services[i%len(services)]
		scenarios[i] = suite.Scenario{
			Name: fmt.Sprintf("Flow %d", i), Service: service,
			Labels: map[string][]string{"stage": {"sit"}},
			Steps: []suite.Step{
				{Endpoint: "login", Service: "auth", Condition: "success", Produces: []string{"token"}},
				{Endpoint: "get-product", Service: service, Condition: "success", Requires: []string{"token"}},
			},
			Deps: []suite.Dep{{From: "login", To: "get-product", Key: "token"}},
		}
	}
	keywords := make([]suite.Keyword, 0, len(services))
	for _, service := range services {
		keywords = append(keywords, suite.Keyword{
			Service: service, Endpoint: "get-product", Conditions: []string{"success"},
			Branches: []suite.Branch{{
				Condition: "success",
				Asserts:   []suite.Assert{{Kind: "status", Expected: 200, Desc: "status is 200"}},
			}},
			Source: "tests/steps/service/" + service + "/get_product.go:10",
		})
	}
	return suite.Model{SuiteVersion: suite.ModelVersion, Scenarios: scenarios, Keywords: keywords}
}

func BenchmarkBuildJourney(b *testing.B) {
	model := benchModel()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = BuildJourney(model)
	}
}

func BenchmarkBuildCoverage(b *testing.B) {
	model := benchModel()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = BuildCoverage(model)
	}
}

func BenchmarkBuildMindmap(b *testing.B) {
	model := benchModel()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = BuildMindmap(model)
	}
}

func BenchmarkBuildDataflow(b *testing.B) {
	model := benchModel()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = BuildDataflow(model)
	}
}
