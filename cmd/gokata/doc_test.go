package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunDocWritesAndChecksPages(t *testing.T) {
	dir := t.TempDir()
	if code := runDoc([]string{"--out", dir}); code != 0 {
		t.Fatalf("runDoc write exit = %d", code)
	}
	if code := runDoc([]string{"--out", dir, "--check"}); code != 0 {
		t.Fatalf("runDoc --check exit = %d after write", code)
	}
	// Corrupt a generated page and confirm --check fails.
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := runDoc([]string{"--out", dir, "--check"}); code != 1 {
		t.Fatalf("runDoc --check exit = %d, want 1 for stale page", code)
	}
}

func TestRunDocRejectsArguments(t *testing.T) {
	if code := runDoc([]string{"extra"}); code != 2 {
		t.Errorf("runDoc exit = %d, want 2", code)
	}
}
