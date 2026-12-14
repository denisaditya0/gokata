package report

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/denisaditya0/gokata/events"
)

const ginkgoReport = `{
  "SuiteDescription": "Scenarios Suite",
  "SuiteSucceeded": false,
  "RunTime": 2000000000,
  "SpecReports": [
    {"LeafNodeText": "Login <ok>", "State": "passed", "RunTime": 500000000,
     "StartTime": "2026-12-14T00:00:00Z"},
    {"LeafNodeText": "Get product", "State": "failed", "RunTime": 1200000000,
     "StartTime": "2026-12-14T00:00:01Z",
     "Failure": {"Message": "status is 500"}}
  ]
}`

func TestNormalize(t *testing.T) {
	stream := []events.Record{{Type: "step"}, {Type: "step"}, {Type: "assertion"}}
	result, err := Normalize("run-1", []byte(ginkgoReport), stream)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "failed" || result.Suite != "Scenarios Suite" || result.RunID != "run-1" {
		t.Errorf("result = %+v", result)
	}
	if len(result.Specs) != 2 || result.Specs[1].Message != "status is 500" {
		t.Errorf("specs = %+v", result.Specs)
	}
	if result.EventCount["step"] != 2 || result.EventCount["assertion"] != 1 {
		t.Errorf("eventCount = %v", result.EventCount)
	}
	if result.Duration != "2s" {
		t.Errorf("duration = %q", result.Duration)
	}
}

func TestNormalizeRejectsBadJSON(t *testing.T) {
	if _, err := Normalize("run-1", []byte("{"), nil); err == nil {
		t.Error("malformed report must fail")
	}
}

func TestRenderers(t *testing.T) {
	result, err := Normalize("run-1", []byte(ginkgoReport), nil)
	if err != nil {
		t.Fatal(err)
	}

	data, err := Render("json", result)
	if err != nil {
		t.Fatal(err)
	}
	var decoded RunResult
	if err := json.Unmarshal(data, &decoded); err != nil || decoded.Status != "failed" {
		t.Fatalf("json = %s, %v", data, err)
	}

	data, err = Render("junit", result)
	if err != nil {
		t.Fatal(err)
	}
	xml := string(data)
	for _, want := range []string{"<testsuites", "<testsuite", `<testcase name="Login &lt;ok&gt;"`, "<failure"} {
		if !strings.Contains(xml, want) {
			t.Errorf("junit missing %q:\n%s", want, xml)
		}
	}

	data, err = Render("markdown", result)
	if err != nil || !strings.Contains(string(data), "- failed Get product: status is 500") {
		t.Errorf("markdown = %s, %v", data, err)
	}
}

func TestJUnitSkipsAreNotFailures(t *testing.T) {
	result := RunResult{
		Suite: "Scenarios Suite",
		Specs: []Spec{
			{Name: "Skipped one", State: "skipped"},
			{Name: "Failed one", State: "failed", Message: "bad"},
		},
	}
	data, err := Render("junit", result)
	if err != nil {
		t.Fatal(err)
	}
	xml := string(data)
	if !strings.Contains(xml, `<skipped`) || !strings.Contains(xml, `skipped="1"`) {
		t.Errorf("skipped spec not reported:\n%s", xml)
	}
	if strings.Count(xml, "<failure") != 1 || !strings.Contains(xml, `failures="1"`) {
		t.Errorf("failure count wrong:\n%s", xml)
	}
}

func TestRendererRegistry(t *testing.T) {
	if err := Register("json", func(RunResult) ([]byte, error) { return nil, nil }); err == nil {
		t.Error("duplicate renderer must fail")
	}
	if _, err := Render("nope", RunResult{}); err == nil {
		t.Error("unknown renderer must fail")
	}
}

func TestClientTemplateOverride(t *testing.T) {
	defer func() { _ = RegisterTemplate(defaultMarkdown) }()
	if err := RegisterTemplate("custom {{.RunID}}"); err != nil {
		t.Fatal(err)
	}
	data, err := Render("markdown", RunResult{RunID: "run-x"})
	if err != nil || string(data) != "custom run-x\n" {
		t.Errorf("custom template = %q, %v", data, err)
	}
	if err := RegisterTemplate("{{"); err == nil {
		t.Error("invalid template must fail")
	}
}
