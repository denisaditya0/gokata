package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type demoFile struct {
	name string
	body string
}

func validModulePath(path string) bool {
	if path == "" || strings.HasSuffix(path, "/") || strings.ContainsAny(path, " \t\r\n\"'`\\") {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if part == "" {
			return false
		}
	}
	return true
}

// runDemo scaffolds a client suite that consumes the published gokata module.
func runDemo(args []string) int {
	if len(args) == 0 || args[0] != "init" {
		fmt.Fprintln(os.Stderr, "demo: usage: gokata demo init [--dir DIR] [--module PATH]")
		return 2
	}
	fs := flag.NewFlagSet("demo init", flag.ContinueOnError)
	dir := fs.String("dir", ".", "target directory")
	module := fs.String("module", "example.com/gokata-demo", "Go module path")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "demo: unexpected arguments; usage: gokata demo init [--dir DIR] [--module PATH]")
		return 2
	}
	if !validModulePath(*module) {
		fmt.Fprintf(os.Stderr, "demo: invalid module path %q; use a Go import path like example.com/acme/suite\n", *module)
		return 2
	}
	files := demoFiles(*module)
	for _, file := range files {
		path := filepath.Join(*dir, file.name)
		if _, err := os.Stat(path); err == nil {
			fmt.Fprintf(os.Stderr, "demo: %s already exists; refusing to overwrite\n", path)
			return 1
		}
	}
	for _, file := range files {
		path := filepath.Join(*dir, file.name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			fmt.Fprintf(os.Stderr, "demo: %v\n", err)
			return 1
		}
		if err := os.WriteFile(path, []byte(file.body), 0644); err != nil {
			fmt.Fprintf(os.Stderr, "demo: %v\n", err)
			return 1
		}
	}
	fmt.Printf("demo: created %d files in %s\n", len(files), *dir)
	fmt.Println("demo: next: go mod tidy")
	fmt.Println("demo: then: GOKATA_MODE=scan DATA_MODE=service DATA_NAME=demo DATA_ENV=sit go test ./tests/scenarios")
	return 0
}

func demoFiles(module string) []demoFile {
	return []demoFile{
		{".gitignore", `reports/
*.db
*.db-shm
*.db-wal
events.jsonl
*.jsonl
*-suite.json
*-astx.json
*-enriched.json
manual-report.json
*.err
*.log
*.test
*.exe
bin/
`},
		{"go.mod", `module ` + module + `

go 1.27.5

require (
	github.com/denisaditya0/gokata v0.6.0
	github.com/onsi/ginkgo/v2 v2.37.0
	github.com/onsi/gomega v1.45.0
)
`},
		{"gokata.yml", `suite: demo-suite
base_url: https://dummyjson.com
timeout: 30s
retry: 1
run_context: stage

labels:
  stage:  {enum: [sit, staging]}
  ticket: {pattern: "^[A-Z][A-Z0-9]+-[0-9]+$"}
  tier:   {enum: [smoke, regression]}

plugins:
  store:
    type: sqlite
    dsn: demo.db
`},
		{"scenarios/demo.yml", `# $schema: https://raw.githubusercontent.com/denisaditya0/gokata/main/scenario.schema.json
scenarios:
  - scenario: Get post
    service: demo
    data: get-post
    labels:
      stage: [sit]
      ticket: [DEMO-1]
      tier: [smoke]
    steps:
      - {endpoint: get-post, service: demo, condition: success}

  - scenario: Get missing post
    service: demo
    data: missing-post
    labels:
      stage: [sit]
      ticket: [DEMO-2]
      tier: [regression]
    steps:
      - {endpoint: get-post, service: demo, condition: not-found}
`},
		{"tests/data/service/demo/sit.yaml", `"get-post":
  post_id: "1"
"missing-post":
  post_id: "999"
`},
		{"tests/steps/service/demo/init.go", `package demo

import "github.com/denisaditya0/gokata/registry"

type Steps struct{ registry.Steps }

func init() {
	registry.RegisterServiceSteps("demo", Steps{})
	registry.RegisterConditions("get-post", "success", "not-found")
}
`},
		{"tests/steps/service/demo/get_post.go", `package demo

import (
	"github.com/denisaditya0/gokata/httpx"
	"github.com/denisaditya0/gokata/state"
)

// ExecuteGetPost calls a real API. The named condition and literal cases make
// the branches visible to gokata astx and gokata lint.
func (s Steps) ExecuteGetPost(condition string) {
	ctx := state.Ctx()
	path := "/posts/" + ctx.TDString("post_id")
	resp := httpx.ExecuteHTTPRequest(httpx.BuildRequest("GET", path, nil))

	switch condition {
	case "success":
		httpx.ValidateStatusCode(resp, 200)
		httpx.ValidateJMESPathNotEmpty(resp.Body, "title")
	case "not-found":
		httpx.ValidateStatusCode(resp, 404)
	}
}
`},
		{"tests/hooks/hooks.go", `package hooks

import (
	"fmt"
	"os"

	"github.com/denisaditya0/gokata/checks"
	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/httpx"
	"github.com/denisaditya0/gokata/registry"
	"github.com/denisaditya0/gokata/state"
	. "github.com/onsi/ginkgo/v2"
)

var _ = SynchronizedBeforeSuite(
	func() []byte {
		registry.ValidateServices("demo")
		// Only process 1 owns the event stream; workers never emit events.
		events.InitEvents()

		mode, name, env := os.Getenv("DATA_MODE"), os.Getenv("DATA_NAME"), os.Getenv("DATA_ENV")
		if mode == "" || name == "" || env == "" {
			fmt.Println("demo: no DATA_* fixture context; running without fixtures")
			return nil
		}
		path := fmt.Sprintf("tests/data/%s/%s/%s.yaml", mode, name, env)
		data := state.ReadTestDataFile(path)
		fmt.Printf("demo: loaded fixtures %s\n", path)
		events.EmitEvent(events.EventSuiteStart, map[string]interface{}{
			"mode": mode, "name": name, "env": env,
		})
		return data
	},
	func(data []byte) {
		checks.InitMode()
		if len(data) > 0 {
			state.ParseTestData(data)
		}
	},
)

var _ = AfterSuite(func() {
	events.EmitEvent(events.EventSuiteEnd, nil)
	events.CloseEvents()
	httpx.CloseHTTPConnections()
})
`},
		{"tests/scenarios/0_suite_test.go", `package features_test

import (
	"testing"

	_ "` + module + `/tests/hooks"
	_ "` + module + `/tests/steps/service/demo"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestFeatures(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Demo Suite")
}
`},
		{"tests/scenarios/demo_test.go", `package features_test

import (
	"github.com/denisaditya0/gokata/suite"
	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("Demo", Label("demo"), func() {
	suite.RunScenarios("demo", []suite.Scenario{
		{
			Name: "Get post",
			Data: "get-post",
			Labels: map[string][]string{
				"stage": {"sit"}, "ticket": {"DEMO-1"}, "tier": {"smoke"},
			},
			Steps: []suite.Step{{Endpoint: "get-post", Service: "demo", Condition: "success"}},
		},
		{
			Name: "Get missing post",
			Data: "missing-post",
			Labels: map[string][]string{
				"stage": {"sit"}, "ticket": {"DEMO-2"}, "tier": {"regression"},
			},
			Steps: []suite.Step{{Endpoint: "get-post", Service: "demo", Condition: "not-found"}},
		},
	})
})
`},
		{"README.md", `Demo client suite generated by gokata demo init.

Two authoring surfaces:
- scenarios/demo.yml is the authoring data gokata lint and gokata suite read.
- tests/scenarios/*.go registers the same scenarios with Ginkgo, which owns
  selection, scheduling and reporting. Keep the two in sync.

Keywords live in tests/steps/service/demo. The condition parameter and its
literal switch cases are the branches lint and scan see. Assertions use
httpx.Validate* so they work in real and scan modes; never put raw Gomega in
keyword code.

Commands:
  go mod tidy
  gokata lint
  gokata suite
  GOKATA_MODE=scan DATA_MODE=service DATA_NAME=demo DATA_ENV=sit go test ./tests/scenarios
  GOKATA_MODE=real DATA_MODE=service DATA_NAME=demo DATA_ENV=sit go test ./tests/scenarios
`},
	}
}
