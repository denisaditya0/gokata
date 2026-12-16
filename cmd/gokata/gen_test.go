package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenWritesRegistrationsFromYAML(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "scenarios")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	yaml := "scenarios:\n  - scenario: Login\n    service: auth\n    data: login\n    steps:\n      - {endpoint: login, service: auth, condition: success}\n"
	if err := os.WriteFile(filepath.Join(dir, "auth.yml"), []byte(yaml), 0644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "tests", "scenarios", "generated_test.go")
	if code := runGen([]string{"--scenarios", dir, "--out", out}); code != 0 {
		t.Fatalf("gen = %d", code)
	}
	first, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(first), `suite.RunScenarios("auth"`) ||
		!strings.Contains(string(first), `Name: "Login"`) {
		t.Errorf("generated source = %s", first)
	}
	if code := runGen([]string{"--scenarios", dir, "--out", out}); code != 0 {
		t.Fatalf("second gen = %d", code)
	}
	second, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Error("re-running gen changed the output")
	}
}
