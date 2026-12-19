package serve

import (
	"bytes"
	"testing"

	"github.com/denisaditya0/gokata/suite"
)

func TestProjectionCacheReusesAndInvalidates(t *testing.T) {
	var cache projectionCache
	model := suite.Model{
		SuiteVersion: suite.ModelVersion,
		Scenarios: []suite.Scenario{{
			Name: "Login", Service: "auth",
			Steps: []suite.Step{{Endpoint: "login", Service: "auth", Condition: "success"}},
		}},
	}
	journeyCalls, coverageCalls := 0, 0
	renderJourney := func(m suite.Model) ([]byte, error) {
		journeyCalls++
		return []byte("journey:" + m.Scenarios[0].Name), nil
	}
	renderCoverage := func(m suite.Model) ([]byte, error) {
		coverageCalls++
		return []byte("coverage:" + m.Scenarios[0].Name), nil
	}

	first, err := cache.journeyBytes(model, renderJourney)
	if err != nil || string(first) != "journey:Login" {
		t.Fatalf("first journey = %q, %v", first, err)
	}
	second, err := cache.journeyBytes(model, renderJourney)
	if err != nil || !bytes.Equal(first, second) {
		t.Fatalf("cached journey = %q, %v", second, err)
	}
	coverage, err := cache.coverageBytes(model, renderCoverage)
	if err != nil || string(coverage) != "coverage:Login" {
		t.Fatalf("coverage = %q, %v", coverage, err)
	}
	if _, err := cache.coverageBytes(model, renderCoverage); err != nil {
		t.Fatal(err)
	}
	if journeyCalls != 1 || coverageCalls != 1 {
		t.Fatalf("render calls journey=%d coverage=%d, want 1 each", journeyCalls, coverageCalls)
	}

	model.Scenarios[0].Name = "Checkout"
	updated, err := cache.journeyBytes(model, renderJourney)
	if err != nil || string(updated) != "journey:Checkout" {
		t.Fatalf("updated journey = %q, %v", updated, err)
	}
	updatedCoverage, err := cache.coverageBytes(model, renderCoverage)
	if err != nil || string(updatedCoverage) != "coverage:Checkout" {
		t.Fatalf("updated coverage = %q, %v", updatedCoverage, err)
	}
	if journeyCalls != 2 || coverageCalls != 2 {
		t.Fatalf("render calls after model change journey=%d coverage=%d, want 2 each", journeyCalls, coverageCalls)
	}
}

func TestProjectionEndpointsFollowModelChange(t *testing.T) {
	s, _ := testServer(t)
	rec := request(t, s.Handler(), "GET", "/v1/suite/journey", "")
	if rec.Code != 200 || s.projections.journey == nil {
		t.Fatalf("initial journey = %d, cache=%v", rec.Code, s.projections.journey)
	}
	s.Model = suite.BuildModel([]suite.Scenario{{
		Name: "Checkout", Service: "checkout",
		Steps: []suite.Step{{Endpoint: "pay", Service: "checkout", Condition: "success"}},
	}})
	rec = request(t, s.Handler(), "GET", "/v1/suite/journey", "")
	if rec.Code != 200 || !bytes.Contains(rec.Body.Bytes(), []byte("Checkout")) {
		t.Fatalf("updated journey = %d %s", rec.Code, rec.Body.String())
	}
	rec = request(t, s.Handler(), "GET", "/v1/suite/coverage", "")
	if rec.Code != 200 || s.projections.coverage == nil {
		t.Fatalf("updated coverage = %d", rec.Code)
	}
}
