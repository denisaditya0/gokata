package lint

import (
	"fmt"
	"testing"

	"github.com/denisaditya0/gokata/astx"
	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/suite"
)

func benchLintInput() (suite.Model, *astx.Scan) {
	scan := &astx.Scan{}
	for i := 0; i < 20; i++ {
		service := fmt.Sprintf("svc%d", i)
		scan.Keywords = append(scan.Keywords, astx.Keyword{
			Service: service, Endpoint: "login", Declared: []string{"success"},
			Conditions: []string{"success"},
			Branches: []astx.Branch{{
				Condition: "success",
				Asserts:   []astx.Assert{{Kind: "status", Expected: 200, Line: 12}},
			}},
			Source: fmt.Sprintf("tests/steps/service/%s/login.go:10", service),
		})
	}
	scenarios := make([]suite.Scenario, 0, 100)
	for i := 0; i < 100; i++ {
		service := fmt.Sprintf("svc%d", i%20)
		scenarios = append(scenarios, suite.Scenario{
			Name: fmt.Sprintf("Scenario %d", i), Service: service,
			Labels: map[string][]string{"stage": {"sit"}},
			Steps: []suite.Step{{
				Endpoint: "login", Service: service, Condition: "success",
			}},
		})
	}
	return suite.BuildModel(scenarios), scan
}

func BenchmarkLintModel(b *testing.B) {
	model, scan := benchLintInput()
	cfg := &config.Config{}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if report := Run(model, scan, cfg); report == nil {
			b.Fatal("nil lint report")
		}
	}
}
