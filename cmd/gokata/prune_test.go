package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRunPruneHonoursDryRunThenRemoves(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "checkouts", "repo1", "deadbeef")
	if err := os.MkdirAll(path, 0755); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-72 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}

	if code := runPrune([]string{"--workspace", dir, "--older-than", "24h", "--dry-run"}); code != 0 {
		t.Fatalf("dry run exit = %d", code)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("dry run removed %s: %v", path, err)
	}
	if code := runPrune([]string{"--workspace", dir, "--older-than", "24h"}); code != 0 {
		t.Fatalf("prune exit = %d", code)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("%s survived pruning", path)
	}
}

func TestRunPruneRejectsZeroAge(t *testing.T) {
	if code := runPrune([]string{"--workspace", t.TempDir(), "--older-than", "0"}); code != 2 {
		t.Errorf("exit = %d, want 2", code)
	}
}
