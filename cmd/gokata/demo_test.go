package main

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDemoInitScaffoldsValidGoFiles(t *testing.T) {
	dir := t.TempDir()
	if code := runDemo([]string{"init", "--dir", dir, "--module", "example.com/x"}); code != 0 {
		t.Fatalf("demo init = %d", code)
	}
	for _, file := range demoFiles("example.com/x") {
		path := filepath.Join(dir, file.name)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(file.name, ".go") {
			if _, err := parser.ParseFile(token.NewFileSet(), file.name, raw, parser.AllErrors); err != nil {
				t.Errorf("%s does not parse: %v", file.name, err)
			}
		}
		if string(raw) != file.body {
			t.Errorf("%s content mismatch", file.name)
		}
	}
	ignore, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(ignore)), "\n")
	for _, entry := range []string{
		"reports/", "*.db", "*.db-shm", "*.db-wal", "events.jsonl", "*.jsonl",
		"*-suite.json", "*-astx.json", "*-enriched.json", "manual-report.json",
		"*.err", "*.log", "*.test", "*.exe", "bin/",
	} {
		found := false
		for _, line := range lines {
			found = found || line == entry
		}
		if !found {
			t.Errorf(".gitignore missing exact line %q", entry)
		}
	}
	suite, err := os.ReadFile(filepath.Join(dir, "tests", "scenarios", "0_suite_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(suite), "example.com/x/tests/hooks") {
		t.Errorf("module path not applied: %s", suite)
	}
	hooks, err := os.ReadFile(filepath.Join(dir, "tests", "hooks", "hooks.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"SynchronizedAfterSuite", "GinkgoParallelProcess()", "mergeEvents", "time.RFC3339Nano", "EventSuiteEnd"} {
		if !strings.Contains(string(hooks), want) {
			t.Errorf("generated hooks missing %q", want)
		}
	}
	if strings.Contains(string(hooks), "var _ = AfterSuite") {
		t.Error("generated hooks use unsynchronized AfterSuite")
	}
	if !strings.Contains(string(hooks), "if GinkgoParallelProcess() != 1") ||
		strings.Count(string(hooks), "events.EmitEvent(events.EventSuiteEnd") != 1 {
		t.Error("suite_end must be emitted once, after the parallel barrier")
	}
}

func TestDemoInitFixtureKeysMatchDataFields(t *testing.T) {
	files := demoFiles("example.com/x")
	contents := map[string]string{}
	for _, file := range files {
		contents[file.name] = file.body
	}
	goSuite := contents["tests/scenarios/demo_test.go"]
	fixture := contents["tests/data/service/demo/sit.yaml"]
	yaml := contents["scenarios/demo.yml"]
	for _, key := range []string{"get-post", "missing-post"} {
		if !strings.Contains(goSuite, `Data: "`+key+`"`) ||
			!strings.Contains(fixture, `"`+key+`":`) ||
			!strings.Contains(yaml, `data: `+key) {
			t.Errorf("fixture key %q is inconsistent across authoring surfaces", key)
		}
	}
}

func TestValidModulePath(t *testing.T) {
	for _, path := range []string{"example.com/x", "example.com/acme/suite", "a/b"} {
		if !validModulePath(path) {
			t.Errorf("%q should be valid", path)
		}
	}
	for _, path := range []string{"", "example.com/x/", "bad path", `bad\path`, "a//b", `"quoted"`} {
		if validModulePath(path) {
			t.Errorf("%q should be invalid", path)
		}
	}
}

func TestDemoInitRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	if code := runDemo([]string{"init", "--dir", dir}); code != 0 {
		t.Fatalf("first init = %d", code)
	}
	if code := runDemo([]string{"init", "--dir", dir}); code == 0 {
		t.Error("second init overwrote existing files")
	}
}

func TestDemoInitRejectsUnknownSubcommand(t *testing.T) {
	if code := runDemo(nil); code != 2 {
		t.Errorf("no subcommand = %d, want 2", code)
	}
	if code := runDemo([]string{"nope"}); code != 2 {
		t.Errorf("unknown subcommand = %d, want 2", code)
	}
}
