package report

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyTemplates(t *testing.T) {
	dir := t.TempDir()
	defer RegisterHTMLTemplate(defaultHTML)
	defer RegisterTemplate(defaultMarkdown)
	write := func(name, body string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if err := ApplyTemplates(map[string]map[string]any{
		"report": {"templates": map[string]any{"html": write("report.html.tmpl", "custom {{.RunID}}")}},
	}, dir); err != nil {
		t.Fatal(err)
	}
	data, err := Render("html", RunResult{RunID: "run-x"})
	if err != nil || string(data) != "custom run-x" {
		t.Fatalf("html = %q, %v", data, err)
	}
	if err := ApplyTemplates(map[string]map[string]any{
		"report": {"templates": map[string]any{"html": write("relative.tmpl", "relative {{.RunID}}")}},
	}, dir); err != nil {
		t.Fatal(err)
	}
	data, _ = Render("html", RunResult{RunID: "run-y"})
	if string(data) != "relative run-y" {
		t.Errorf("relative template = %q", data)
	}
	if err := ApplyTemplates(map[string]map[string]any{
		"report": {"templates": map[string]any{"markdown": write("report.md.tmpl", "custom {{.RunID}}")}},
	}, dir); err != nil {
		t.Fatal(err)
	}
	data, _ = Render("markdown", RunResult{RunID: "run-z"})
	if string(data) != "custom run-z\n" {
		t.Errorf("markdown template = %q", data)
	}
}

func TestRenderWithTemplates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.tmpl")
	if err := os.WriteFile(path, []byte("checkout {{.RunID}}"), 0o644); err != nil {
		t.Fatal(err)
	}
	templates, err := LoadTemplates(map[string]map[string]any{
		"report": {"templates": map[string]any{"html": "report.tmpl"}},
	}, dir)
	if err != nil || templates["html"] != "checkout {{.RunID}}" {
		t.Fatalf("LoadTemplates = %v, %v", templates, err)
	}
	defer RegisterHTMLTemplate(defaultHTML)
	defer RegisterTemplate(defaultMarkdown)
	if err := RegisterHTMLTemplate("server {{.RunID}}"); err != nil {
		t.Fatal(err)
	}

	data, err := RenderWith("html", RunResult{RunID: "run-1"}, templates)
	if err != nil || string(data) != "checkout run-1" {
		t.Fatalf("scoped html = %q, %v", data, err)
	}
	data, err = RenderWith("html", RunResult{RunID: "run-2", Status: "passed"}, Templates{})
	if err != nil || !strings.Contains(string(data), "<!DOCTYPE html>") || strings.Contains(string(data), "server") {
		t.Errorf("empty scoped html = %q, %v", data, err)
	}
	data, err = RenderWith("html", RunResult{RunID: "run-3"}, nil)
	if err != nil || string(data) != "server run-3" {
		t.Errorf("nil templates html = %q, %v", data, err)
	}
	data, err = RenderWith("markdown", RunResult{RunID: "run-4"}, Templates{"markdown": "md {{.RunID}}"})
	if err != nil || string(data) != "md run-4\n" {
		t.Errorf("scoped markdown = %q, %v", data, err)
	}
	data, err = RenderWith("json", RunResult{RunID: "run-5"}, templates)
	if err != nil || !strings.Contains(string(data), `"runId": "run-5"`) {
		t.Errorf("json with templates = %q, %v", data, err)
	}
	encoded, err := EncodeTemplates(templates)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseTemplates(encoded)
	if err != nil || parsed["html"] != templates["html"] {
		t.Errorf("ParseTemplates = %v, %v", parsed, err)
	}
}

func TestApplyTemplatesRejectsBadConfig(t *testing.T) {
	if err := ApplyTemplates(nil, "."); err != nil {
		t.Fatalf("no config: %v", err)
	}
	dir := t.TempDir()
	missing := map[string]map[string]any{
		"report": {"templates": map[string]any{"html": "missing.tmpl"}},
	}
	if err := ApplyTemplates(missing, dir); err == nil {
		t.Error("missing template file accepted")
	}
	if err := os.WriteFile(filepath.Join(dir, "pdf.tmpl"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	unknown := map[string]map[string]any{
		"report": {"templates": map[string]any{"pdf": "pdf.tmpl"}},
	}
	err := ApplyTemplates(unknown, dir)
	if err == nil || !strings.Contains(err.Error(), "unknown template format") {
		t.Fatalf("unknown format error = %v", err)
	}
	notString := map[string]map[string]any{
		"report": {"templates": map[string]any{"html": 42}},
	}
	if err := ApplyTemplates(notString, dir); err == nil {
		t.Error("non-string template path accepted")
	}
	malformed := map[string]map[string]any{
		"report": {"templates": "not-a-map"},
	}
	if err := ApplyTemplates(malformed, dir); err == nil {
		t.Error("malformed templates block accepted")
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.tmpl"), []byte("{{"), 0o644); err != nil {
		t.Fatal(err)
	}
	badSyntax := map[string]map[string]any{
		"report": {"templates": map[string]any{"html": "bad.tmpl"}},
	}
	if err := ApplyTemplates(badSyntax, dir); err == nil {
		t.Error("malformed template syntax accepted")
	}
}
