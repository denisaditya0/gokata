package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/denisaditya0/gokata/store"
)

func testCLIConfig(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gokata.yml")
	if err := os.WriteFile(path, []byte("suite: cli-test\n"), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReportRendersStoredRun(t *testing.T) {
	dir := t.TempDir()
	st, err := store.NewFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	raw := `[{"SuiteDescription":"CLI Suite","SuiteSucceeded":false,"RunTime":1000000000,
	  "SpecReports":[{"LeafNodeText":"A","State":"passed"},{"LeafNodeText":"B","State":"failed"}]}]`
	if err := st.Put(ctx, store.Run{ID: "run-1", Status: "failed"}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutArtifact(ctx, "run-1", "ginkgo.json", []byte(raw)); err != nil {
		t.Fatal(err)
	}
	cfg := testCLIConfig(t)
	for format, want := range map[string]string{
		"html": "<!DOCTYPE html>", "junit": "<testsuites", "json": `"runId"`, "markdown": "# CLI Suite",
	} {
		out := filepath.Join(t.TempDir(), "report.out")
		if code := runReport([]string{"run-1", "--format", format, "--store", dir, "--config", cfg, "--out", out}); code != 0 {
			t.Fatalf("%s: code %d", format, code)
		}
		data, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), want) {
			t.Errorf("%s: missing %q in %s", format, want, data)
		}
	}
}

func TestSCPLikeRepoURLIsNotMadeAbsolute(t *testing.T) {
	for _, value := range []string{"git@github.com:org/repo.git", "user@host:path"} {
		if !scpLike(value) {
			t.Errorf("%q should be scp-like", value)
		}
	}
	for _, value := range []string{"./suite", "https://host/repo", "/abs/repo"} {
		if scpLike(value) {
			t.Errorf("%q should not be scp-like", value)
		}
	}
}

func TestRunAndReportValidateArguments(t *testing.T) {
	if code := runRun(nil); code != 2 {
		t.Errorf("run without --binary = %d", code)
	}
	if code := runRun([]string{"--binary", "x", "--mode", "nope"}); code != 2 {
		t.Errorf("run with bad mode = %d", code)
	}
	if code := runRun([]string{"--binary", "x", "--seed=-1"}); code != 2 {
		t.Errorf("run with negative seed = %d", code)
	}
	if code := runRun([]string{"--binary", "x", "--flake-attempts=-1"}); code != 2 {
		t.Errorf("run with negative flake attempts = %d", code)
	}
	if code := runReport([]string{"--format", "pdf"}); code != 2 {
		t.Errorf("report with bad format = %d", code)
	}
	if code := runReport([]string{"run-a", "run-b"}); code != 2 {
		t.Errorf("report with two run ids = %d", code)
	}
}
