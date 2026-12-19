package report

import (
	"strings"
	"testing"
)

const arrayReport = `[
  {"SuiteDescription":"parallel suite","SuiteSucceeded":true,"RunTime":1000000000,
   "SpecReports":[{"LeafNodeText":"Spec A","State":"passed","StartTime":"2026-12-15T00:00:00Z","RunTime":500000000}]},
  {"SuiteDescription":"parallel suite","SuiteSucceeded":false,"RunTime":2000000000,
   "SpecReports":[{"LeafNodeText":"Spec B","State":"failed","StartTime":"2026-12-15T00:00:01Z","RunTime":1000000000,"Failure":{"Message":"status 500"}}]}
]`

func TestNormalizeAcceptsGinkgoArray(t *testing.T) {
	result, err := Normalize("run-1", []byte(arrayReport), nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "failed" || result.Suite != "parallel suite" {
		t.Errorf("result = %+v", result)
	}
	if len(result.Specs) != 2 || result.Specs[0].Name != "Spec A" || result.Specs[1].Name != "Spec B" {
		t.Fatalf("specs = %+v", result.Specs)
	}
	if result.Duration != "2s" {
		t.Errorf("duration = %q, want 2s", result.Duration)
	}
	if result.Specs[1].Message != "status 500" {
		t.Errorf("failure message lost: %+v", result.Specs[1])
	}
	if got := result.StartedAt.Format("15:04:05"); got != "00:00:00" {
		t.Errorf("StartedAt = %q, want earliest spec start", got)
	}
}

func TestNormalizeArrayAllPassing(t *testing.T) {
	raw := `[{"SuiteDescription":"s","SuiteSucceeded":true,"RunTime":0,
	  "StartTime":"2026-12-15T00:00:00Z","SpecReports":[{"LeafNodeText":"A","State":"passed","StartTime":"2026-12-15T00:00:01Z"}]}]`
	result, err := Normalize("run-1", []byte(raw), nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "passed" || result.Duration != "0s" {
		t.Errorf("result = %+v", result)
	}
	if got := result.StartedAt.Format("15:04:05"); got != "00:00:00" {
		t.Errorf("StartedAt = %q, want report start", got)
	}
}

func TestNormalizeCapturesSeedFlakesAndWriterOutput(t *testing.T) {
	raw := `[{"SuiteDescription":"s","SuiteSucceeded":true,
	  "SuiteConfig":{"RandomSeed":12345},
	  "SpecReports":[
	    {"LeafNodeText":"Flaky","State":"passed","NumAttempts":2,"MaxFlakeAttempts":2,
	     "CapturedGinkgoWriterOutput":"STEP: login\n"},
	    {"LeafNodeText":"Solid","State":"passed","NumAttempts":1}]}]`
	result, err := Normalize("run-1", []byte(raw), nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Seed != 12345 {
		t.Errorf("seed = %d, want 12345", result.Seed)
	}
	flaky, solid := result.Specs[0], result.Specs[1]
	if flaky.Attempts != 2 || !flaky.Flaky || flaky.Output != "STEP: login\n" {
		t.Errorf("flaky spec = %+v", flaky)
	}
	if solid.Attempts != 0 || solid.Flaky || solid.Output != "" {
		t.Errorf("solid spec = %+v", solid)
	}
}

func TestNormalizeSkipsNamelessGinkgoNodes(t *testing.T) {
	raw := `[{"SuiteDescription":"s","SuiteSucceeded":true,"RunTime":1000000000,
	  "StartTime":"2026-12-15T00:00:00Z",
	  "SpecReports":[{"State":"passed"},{"LeafNodeText":"Real scenario","State":"passed"}]}]`
	result, err := Normalize("run-1", []byte(raw), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Specs) != 1 || result.Specs[0].Name != "Real scenario" {
		t.Errorf("specs = %+v, want only the named scenario", result.Specs)
	}
}

func TestNormalizeRejectsEmptyArrayAndBadJSON(t *testing.T) {
	if _, err := Normalize("run-1", []byte(`[]`), nil); err == nil || !strings.Contains(err.Error(), "empty ginkgo report array") {
		t.Errorf("empty array error = %v", err)
	}
	if _, err := Normalize("run-1", []byte(`[`), nil); err == nil {
		t.Error("malformed array accepted")
	}
	if _, err := Normalize("run-1", []byte(``), nil); err == nil {
		t.Error("empty input accepted")
	}
	for _, bad := range []string{`null`, `[null]`, `{}`} {
		if _, err := Normalize("run-1", []byte(bad), nil); err == nil {
			t.Errorf("%s accepted as a report", bad)
		}
	}
}
