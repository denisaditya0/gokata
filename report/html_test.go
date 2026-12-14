package report

import (
	"strings"
	"testing"
)

func TestHTMLRendererEscapesAndRestrictsFields(t *testing.T) {
	result := RunResult{
		RunID: "run-1", Suite: "S", Status: "failed",
		Specs:      []Spec{{Name: "<script>x</script>", State: "failed", Message: "a <b>& c"}},
		EventCount: map[string]int{"sensitive-marker": 7},
	}
	data, err := Render("html", result)
	if err != nil {
		t.Fatal(err)
	}
	body := string(data)
	if !strings.Contains(body, "<!DOCTYPE html>") {
		t.Fatalf("not a full document: %s", body)
	}
	if strings.Contains(body, "<script>") || !strings.Contains(body, "&lt;script&gt;") {
		t.Errorf("spec name not escaped: %s", body)
	}
	if !strings.Contains(body, "&lt;b&gt;&amp; c") {
		t.Errorf("message not escaped: %s", body)
	}
	if strings.Contains(body, "sensitive-marker") {
		t.Error("event data leaked into HTML report")
	}
	if !strings.Contains(body, "0 passed · 1 failed") {
		t.Errorf("counts missing: %s", body)
	}
}

func TestRegisterHTMLTemplate(t *testing.T) {
	defer RegisterHTMLTemplate(defaultHTML)
	if err := RegisterHTMLTemplate("custom {{.RunID}}"); err != nil {
		t.Fatal(err)
	}
	data, err := Render("html", RunResult{RunID: "run-x"})
	if err != nil || string(data) != "custom run-x" {
		t.Fatalf("custom html = %q, %v", data, err)
	}
	if err := RegisterHTMLTemplate("{{"); err == nil {
		t.Error("invalid template accepted")
	}
}
