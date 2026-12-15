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
	contents := map[string]string{}
	for _, file := range demoFiles("example.com/x") {
		path := filepath.Join(dir, file.name)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		contents[file.name] = file.body
		if strings.HasSuffix(file.name, ".go") {
			if _, err := parser.ParseFile(token.NewFileSet(), file.name, raw, parser.AllErrors); err != nil {
				t.Errorf("%s does not parse: %v", file.name, err)
			}
		}
		if string(raw) != file.body {
			t.Errorf("%s content mismatch", file.name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "reports", ".gitkeep")); err != nil {
		t.Error("generated reports/ folder is missing")
	}
	ignore, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(ignore)), "\n")
	for _, entry := range []string{
		"reports/*", "!reports/.gitkeep", "*.db", "*.db-shm", "*.db-wal", "events.jsonl", "*.jsonl",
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
	for _, service := range []string{"demo", "user", "product"} {
		if !strings.Contains(string(suite), "tests/steps/service/"+service) {
			t.Errorf("0_suite_test.go missing service %q", service)
		}
		if _, err := os.Stat(filepath.Join(dir, "tests", "steps", "service", service)); err != nil {
			t.Errorf("missing service %q: %v", service, err)
		}
	}
	if !strings.Contains(contents["tests/hooks/hooks.go"], `[]string{"demo", "product", "user"}`) {
		t.Error("generated hooks do not register all three services")
	}
	if !strings.Contains(contents["tests/hooks/hooks.go"], `registry.ValidateServices("demo", "user", "product")`) {
		t.Error("generated hooks do not validate all three services")
	}
	if !strings.Contains(contents["gokata.yml"], "reports/demo.db") {
		t.Error("generated store should live under reports/")
	}
	for _, want := range []string{
		"scenarios/*.yml", "tests/scenarios/*.go", "data: key",
		"tests/data/<env>.yaml", "tests/data/service/<service>/<env>.yaml",
		"reports/", "tests/steps/service/<service>/*.go",
	} {
		if !strings.Contains(contents["README.md"], want) {
			t.Errorf("generated README missing %q", want)
		}
	}
	for _, want := range []string{
		`"tests", "data", env+".yaml"`,
		`"tests/data/service/%s/%s.yaml", service, env`,
	} {
		if !strings.Contains(contents["tests/hooks/hooks.go"], want) {
			t.Errorf("generated hooks missing data rule %q", want)
		}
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
	services := map[string][]string{
		"demo":    {"get-post", "missing-post"},
		"user":    {"get-user", "missing-user"},
		"product": {"get-product"},
	}
	for service, keys := range services {
		goSuite := contents["tests/scenarios/"+service+"_test.go"]
		fixture := contents["tests/data/service/"+service+"/sit.yaml"]
		yaml := contents["scenarios/"+service+".yml"]
		for _, key := range keys {
			if !strings.Contains(goSuite, `Data: "`+key+`"`) ||
				!strings.Contains(fixture, `"`+key+`":`) ||
				!strings.Contains(yaml, `data: `+key) {
				t.Errorf("%s: fixture key %q is inconsistent across authoring surfaces", service, key)
			}
		}
	}
	for _, key := range []string{"get-post", "missing-post", "get-user", "missing-user", "get-product"} {
		if !strings.Contains(contents["tests/data/sit.yaml"], `"`+key+`":`) {
			t.Errorf("canonical fixture missing %q", key)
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
