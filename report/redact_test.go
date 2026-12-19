package report

import (
	"strings"
	"testing"
)

func TestRenderMasksSpecMessagesInEveryFormat(t *testing.T) {
	t.Setenv("GOKATA_TEST_TOKEN", "supersecretvalue")
	result := RunResult{
		RunID: "run-1", Suite: "S", Status: "failed",
		Specs: []Spec{{Name: "Login", State: "failed", Message: "failure supersecretvalue"}},
	}
	for _, format := range []string{"json", "junit", "markdown", "html"} {
		data, err := Render(format, result)
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		if strings.Contains(string(data), "supersecretvalue") {
			t.Errorf("%s leaked the secret: %s", format, data)
		}
		if !strings.Contains(string(data), "failure") {
			t.Errorf("%s lost the diagnostic: %s", format, data)
		}
	}
}

var auditSeen string

func TestRenderMasksForClientRenderer(t *testing.T) {
	if !HasFormat("audit-test") {
		if err := Register("audit-test", func(result RunResult) ([]byte, error) {
			auditSeen = result.Specs[0].Message
			return []byte("ok"), nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	auditSeen = ""
	if _, err := Render("audit-test", RunResult{Specs: []Spec{{Message: "token=abcdefgh1234"}}}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(auditSeen, "abcdefgh1234") {
		t.Errorf("client renderer saw raw message: %q", auditSeen)
	}
}

func TestRenderMasksSpecOutput(t *testing.T) {
	t.Setenv("GOKATA_TEST_TOKEN", "supersecretvalue")
	result := RunResult{
		RunID: "run-1", Suite: "S", Status: "failed",
		Specs: []Spec{{Name: "Login", State: "failed", Output: "request token=supersecretvalue"}},
	}
	data, err := Render("json", result)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "supersecretvalue") {
		t.Errorf("json report leaked output: %s", data)
	}
}

func TestNormalizeKeepsRawData(t *testing.T) {
	result, err := Normalize("run-1", []byte(`{"suiteDescription":"S","suiteSucceeded":false,"specReports":[{"leafNodeText":"Login","state":"failed","failure":{"message":"status is 500"}}]}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Specs[0].Message != "status is 500" {
		t.Errorf("Normalize masked raw data: %+v", result.Specs)
	}
}
