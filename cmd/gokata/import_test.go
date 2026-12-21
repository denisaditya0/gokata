package main

import (
	"os"
	"path/filepath"
	"testing"
)

const importSpec = `openapi: 3.0.0
paths:
  /ping:
    get:
      operationId: ping
      summary: Ping the service
      responses: {"200": {description: ok}}
  /broken:
    get:
      operationId: broken
      responses: {"500": {description: boom}}
`

func writeSpec(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "openapi.yml")
	if err := os.WriteFile(path, []byte(importSpec), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunImportWritesScaffoldsAndReportsFindings(t *testing.T) {
	spec := writeSpec(t)
	out := filepath.Join(t.TempDir(), "scenarios", "openapi.yml")
	steps := t.TempDir()
	if code := runImport([]string{"--spec", spec, "--service", "demo", "--steps", steps, "--out", out}); code != 0 {
		t.Fatalf("import exit = %d", code)
	}
	body, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("scenario file missing: %v", err)
	}
	if len(body) == 0 {
		t.Error("empty scenario file")
	}
	if code := runImport([]string{"--spec", spec, "--service", "demo", "--steps", steps, "--out", out}); code != 1 {
		t.Errorf("overwrite without --force = %d, want 1", code)
	}
	if code := runImport([]string{"--spec", spec, "--service", "demo", "--steps", steps, "--out", out, "--force"}); code != 0 {
		t.Errorf("forced overwrite = %d", code)
	}
}

func TestRunImportStrictFindsMissingEndpoints(t *testing.T) {
	spec := writeSpec(t)
	out := filepath.Join(t.TempDir(), "openapi.yml")
	code := runImport([]string{"--spec", spec, "--service", "demo", "--steps", t.TempDir(), "--out", out, "--strict"})
	if code != 3 {
		t.Errorf("strict import = %d, want 3", code)
	}
}

func TestRunImportRejectsOversizedSpec(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.yml")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(maxSpecBytes + 1); err != nil {
		t.Fatal(err)
	}
	file.Close()
	if code := runImport([]string{"--spec", path, "--service", "demo", "--steps", t.TempDir()}); code != 1 {
		t.Errorf("oversized spec exit = %d, want 1", code)
	}
}

func TestRunImportRejectsExtraArguments(t *testing.T) {
	if code := runImport([]string{"openapi", "--spec", writeSpec(t), "--service", "demo", "stray"}); code != 2 {
		t.Errorf("extra argument exit = %d, want 2", code)
	}
}

func TestRunImportNeedsSpecAndService(t *testing.T) {
	if code := runImport([]string{"--spec", writeSpec(t)}); code != 2 {
		t.Errorf("missing service = %d, want 2", code)
	}
}
