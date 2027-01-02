package main

import (
	"encoding/json"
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
	scaffold, err := demoFiles("example.com/x")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, file := range scaffold {
		names[file.name] = true
	}
	for _, stale := range []string{
		"tests/scenarios/demo_test.go", "tests/scenarios/user_test.go", "tests/scenarios/product_test.go",
		"scenarios/demo.yml", "scenarios/user.yml", "scenarios/product.yml",
	} {
		if names[stale] {
			t.Errorf("Go-authoritative scaffold should not contain %s", stale)
		}
	}
	for _, file := range scaffold {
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
	if !strings.Contains(contents["tests/hooks/hooks.go"], `registry.ValidateServices("demo", "user", "product")`) {
		t.Error("generated hooks do not validate all three services")
	}
	if !strings.Contains(contents["gokata.yml"], "reports/demo.db") {
		t.Error("generated store should live under reports/")
	}
	if !strings.Contains(contents["go.mod"], "github.com/denisaditya0/gokata v1.4.6") {
		t.Error("generated go.mod missing v1.4.6 module pin")
	}
	for _, want := range []string{"service_base_urls:", "retry:", "database:"} {
		if !strings.Contains(contents["gokata.yml"], want) {
			t.Errorf("generated gokata.yml missing %q", want)
		}
	}
	for _, want := range []string{
		"authoring.source: go", "tests/scenarios/generated_test.go", "fixture label",
		".zed/tasks.json", "cmd/gokata@v1.4.6",
		"tests/data/<env>.yaml", "tests/data/service/<service>/<env>.yaml",
		"reports/", "tests/steps/service/<service>/*.go",
	} {
		if !strings.Contains(contents["README.md"], want) {
			t.Errorf("generated README missing %q", want)
		}
	}
	hooks, err := os.ReadFile(filepath.Join(dir, "tests", "hooks", "hooks.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"SynchronizedAfterSuite", "httpx.CloseHTTPConnections()",
		`events.Owner() != "runner"`, "events.Merge(base)",
	} {
		if !strings.Contains(string(hooks), want) {
			t.Errorf("generated hooks missing %q", want)
		}
	}
	for _, unwanted := range []string{"ParseTestData", "func mergeEvents"} {
		if strings.Contains(string(hooks), unwanted) {
			t.Errorf("generated hooks should not own %q", unwanted)
		}
	}
}

func TestDemoInitFixtureKeysMatchDataFields(t *testing.T) {
	files, err := demoFiles("example.com/x")
	if err != nil {
		t.Fatal(err)
	}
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
		goSuite := contents["tests/scenarios/generated_test.go"]
		fixture := contents["tests/data/service/"+service+"/sit.yaml"]
		for _, key := range keys {
			if !strings.Contains(goSuite, `"`+key+`"`) ||
				!strings.Contains(fixture, `"`+key+`":`) {
				t.Errorf("%s: fixture key %q absent from registrations or fixtures", service, key)
			}
		}
	}
	if strings.Contains(contents["tests/scenarios/generated_test.go"], "Data: ") {
		t.Error("generated scenarios must not carry data keys")
	}
	for _, key := range []string{"get-post", "missing-post", "get-user", "missing-user", "get-product"} {
		if !strings.Contains(contents["tests/data/sit.yaml"], `"`+key+`":`) {
			t.Errorf("canonical fixture missing %q", key)
		}
	}
}

func TestDemoZedTasks(t *testing.T) {
	files, err := demoFiles("example.com/x")
	if err != nil {
		t.Fatal(err)
	}
	var body, readme string
	for _, file := range files {
		if file.name == ".zed/tasks.json" {
			body = file.body
		}
		if file.name == "README.md" {
			readme = file.body
		}
	}
	if body == "" {
		t.Fatal(".zed/tasks.json not scaffolded")
	}
	var tasks []map[string]any
	if err := json.Unmarshal([]byte(body), &tasks); err != nil {
		t.Fatalf("zed tasks is not JSON: %v", err)
	}
	found := map[string]string{}
	for _, task := range tasks {
		label, _ := task["label"].(string)
		command, _ := task["command"].(string)
		found[label] = command
	}
	if found["gokata: lint suite"] != "gokata lint" || found["gokata: suite model"] != "gokata suite" {
		t.Errorf("Zed tasks missing or wrong: %s", body)
	}
	if !strings.Contains(readme, "task: spawn") || !strings.Contains(readme, "PATH") {
		t.Errorf("generated README missing Zed task guidance: %s", readme)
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
