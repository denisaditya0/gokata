package events

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRedactMasksSensitiveKeys(t *testing.T) {
	data := map[string]any{
		"password": "hunter2",
		"nested":   []any{map[string]any{"private_key": "pem"}},
		"name":     "Login",
	}
	out, ok := Redact(data).(map[string]any)
	if !ok || out["password"] != "***" {
		t.Fatalf("password not masked: %v", out)
	}
	nested := out["nested"].([]any)[0].(map[string]any)
	if nested["private_key"] != "***" || out["name"] != "Login" {
		t.Errorf("nested = %v, name = %v", nested, out["name"])
	}
}

func TestRedactPreservesSensitiveContainerShape(t *testing.T) {
	data := map[string]any{
		"labels": map[string]any{"token": []any{"abc123", "def456"}},
	}
	out, ok := Redact(data).(map[string]any)
	if !ok {
		t.Fatalf("unexpected shape: %T", out)
	}
	labels, ok := out["labels"].(map[string]any)
	if !ok {
		t.Fatalf("labels shape: %T", out["labels"])
	}
	values, ok := labels["token"].([]any)
	if !ok || len(values) != 2 || values[0] != "***" || values[1] != "***" {
		t.Errorf("masked slice = %#v", labels["token"])
	}
}

func TestRedactMasksTokenOnlyUserinfo(t *testing.T) {
	for _, input := range []string{
		"GET https://ghp_secret123@github.com/org/repo failed",
		"https://ghp_secret123@github.com/org/repo",
	} {
		got := RedactText(input)
		if strings.Contains(got, "ghp_secret123") || !strings.Contains(got, "***@") {
			t.Errorf("redacted = %q", got)
		}
	}
	if got := RedactURL("https://ghp_secret123@github.com/org/repo"); strings.Contains(got, "ghp_secret123") {
		t.Errorf("redacted URL = %q", got)
	}
}

func TestRedactTextMasksCredentialValues(t *testing.T) {
	t.Setenv("GOKATA_TEST_API_TOKEN", "supersecretvalue")
	cases := []struct {
		name, input, forbidden string
	}{
		{"env value", "failed with supersecretvalue", "supersecretvalue"},
		{"bearer", "Authorization: Bearer abcdefghijklmnopqrstuvwxyz", "abcdefghijklmnopqrstuvwxyz"},
		{"jwt", "token eyJabc123456.def456789.ghi987654", "eyJabc123456"},
		{"pem", "-----BEGIN PRIVATE KEY-----\nabc\n-----END PRIVATE KEY-----", "BEGIN PRIVATE KEY"},
		{"pair", "accessToken=abcdefgh1234", "abcdefgh1234"},
		{"url", "https://user:hunter22@example.com/x?api_key=abcdefgh99", "hunter22"},
		{"url query", "https://example.com/x?access_token=abcdefgh99&page=2", "abcdefgh99"},
	}
	for _, tc := range cases {
		got := RedactText(tc.input)
		if strings.Contains(got, tc.forbidden) {
			t.Errorf("%s: %q still present in %q", tc.name, tc.forbidden, got)
		}
	}
	if got := RedactURL("https://example.com/x?access_token=abcdefgh99&page=2"); !strings.Contains(got, "page=2") {
		t.Errorf("query lost: %q", got)
	}
	if got := RedactURL("https://example.com/x?q=supersecretvalue&page=2"); strings.Contains(got, "supersecretvalue") {
		t.Errorf("env value leaked via URL: %q", got)
	}
	if got := RedactURL("https://example.com/x?sig=abcdefgh99&page=2"); strings.Contains(got, "abcdefgh99") {
		t.Errorf("signature leaked via URL: %q", got)
	}
	if got := RedactURL("https://example.com/x?api_key=${DB_PASSWORD}&page=2"); !strings.Contains(got, "${DB_PASSWORD}") {
		t.Errorf("placeholder masked via URL: %q", got)
	}
}

func TestRedactTextKeepsPathsAndPlaceholders(t *testing.T) {
	t.Setenv("PWD", "/home/runner/work/gokata")
	t.Setenv("OLDPWD", "/home/runner/work/old")
	t.Setenv("GOKATA_TEST_TOKEN", "supersecretvalue")
	got := RedactText("open /home/runner/work/gokata/tests/x.yml: failure ${DB_TOKEN}")
	if !strings.Contains(got, "/home/runner/work/gokata/tests/x.yml") {
		t.Errorf("working directory was masked: %q", got)
	}
	if !strings.Contains(got, "${DB_TOKEN}") {
		t.Errorf("placeholder was masked: %q", got)
	}
	for _, input := range []string{
		`{"access_token":"abcdefgh1234","page":2}`,
		`{"password":"***","page":2}`,
		`{"password":"${DB_PASSWORD}","page":2}`,
	} {
		masked := RedactText(input)
		if !json.Valid([]byte(masked)) {
			t.Errorf("masked JSON is invalid: %q", masked)
		}
		if strings.Contains(masked, "abcdefgh1234") || !strings.Contains(masked, "page") {
			t.Errorf("unexpected mask: %q", masked)
		}
		if strings.Contains(input, "${") && !strings.Contains(masked, "${DB_PASSWORD}") {
			t.Errorf("placeholder was masked: %q", masked)
		}
	}
}

func TestRedactTextKeepsDiagnostics(t *testing.T) {
	for _, text := range []string{
		"status is 500", "expected 200 for alice", "token bucket is empty",
		"authorization is required",
	} {
		if got := RedactText(text); got != text {
			t.Errorf("%q became %q", text, got)
		}
	}
	if got := RedactText("***"); got != "***" {
		t.Errorf("not idempotent: %q", got)
	}
}

func TestEmitRedactsFreeText(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	t.Setenv("GOKATA_EVENTS_FILE", path)
	t.Setenv("GOKATA_TEST_TOKEN", "s3cr3tvalue")
	InitEvents()
	EmitEvent(EventScenarioEnd, map[string]any{"name": "Login", "error": "failure s3cr3tvalue"})
	CloseEvents()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "s3cr3tvalue") {
		t.Errorf("secret leaked to artifact: %s", raw)
	}
	if !strings.Contains(string(raw), "failure") {
		t.Errorf("diagnostic lost: %s", raw)
	}
	// Emitting after close is a no-op.
	EmitEvent(EventScenarioEnd, map[string]any{"name": "After"})
	raw2, _ := os.ReadFile(path)
	if string(raw2) != string(raw) {
		t.Error("emit after close wrote to the stream")
	}
}
