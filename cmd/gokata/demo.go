package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/denisaditya0/gokata/codegen"
	"github.com/denisaditya0/gokata/suite"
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
	files, err := demoFiles(*module)
	if err != nil {
		fmt.Fprintf(os.Stderr, "demo: %v\n", err)
		return 1
	}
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
	fmt.Println("demo: then: GOKATA_MODE=scan DATA_ENV=sit go test ./tests/scenarios")
	return 0
}

func demoFiles(module string) ([]demoFile, error) {
	files := []demoFile{
		{".gitignore", `reports/*
!reports/.gitkeep
*.db
*.db-shm
*.db-wal
events.jsonl
*.jsonl
*.jsonl.*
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
		{"reports/.gitkeep", ""},
		{".zed/tasks.json", `[
  {
    "label": "gokata: lint suite",
    "command": "gokata lint",
    "use_new_terminal": false,
    "allow_concurrent_runs": false,
    "save": "all",
    "reveal": "always"
  },
  {
    "label": "gokata: suite model",
    "command": "gokata suite",
    "use_new_terminal": false,
    "allow_concurrent_runs": false,
    "save": "none",
    "reveal": "always"
  }
]
`},
		{"go.mod", `module ` + module + `

go 1.27.5

require (
	github.com/denisaditya0/gokata v1.4.4
	github.com/onsi/ginkgo/v2 v2.40.1
	github.com/onsi/gomega v1.47.2
)
`},
		{"gokata.yml", `suite: demo-suite
base_url: https://dummyjson.com
timeout: 30s
retry: 1
# Retry tuning: retry_base: 250ms, retry_max_delay: 2s, retry_jitter: 0.2
run_context: stage

# Per-service base URLs; keywords for a service resolve against its entry,
# falling back to base_url.
service_base_urls:
  demo: https://dummyjson.com
  user: https://dummyjson.com
  product: https://dummyjson.com

# SQL connections for dbx.Execute; ${VAR} is interpolated from the
# environment or mounted secret files.
# database:
#   warehouse:
#     driver: postgres
#     dsn: ${WAREHOUSE_DSN}
#     max_open_conns: 4
#     conn_max_lifetime: 30m
#     ping_timeout: 5s

authoring:
  source: go        # no scenarios/*.yml; model comes from Go registrations

labels:
  stage:  {enum: [sit, staging]}
  ticket: {pattern: "^[A-Z][A-Z0-9]+-[0-9]+$"}
  tier:   {enum: [smoke, regression]}
  fixture: {enum: [get-post, missing-post, get-user, missing-user, get-product]}

plugins:
  store:
    type: sqlite
    dsn: reports/demo.db
`},
		{"scenarios/demo.yml", `# $schema: https://raw.githubusercontent.com/denisaditya0/gokata/main/scenario.schema.json
scenarios:
  - scenario: Get post
    service: demo
    labels:
      fixture: [get-post]
      stage: [sit]
      ticket: [DEMO-1]
      tier: [smoke]
    steps:
      - {endpoint: get-post, service: demo, condition: success}

  - scenario: Get missing post
    service: demo
    labels:
      fixture: [missing-post]
      stage: [sit]
      ticket: [DEMO-2]
      tier: [regression]
    steps:
      - {endpoint: get-post, service: demo, condition: not-found}
`},
		{"scenarios/user.yml", `# $schema: https://raw.githubusercontent.com/denisaditya0/gokata/main/scenario.schema.json
scenarios:
  - scenario: Get user
    service: user
    labels:
      fixture: [get-user]
      stage: [sit]
      ticket: [DEMO-10]
      tier: [smoke]
    steps:
      - {endpoint: get-user, service: user, condition: success}

  - scenario: Get missing user
    service: user
    labels:
      fixture: [missing-user]
      stage: [sit]
      ticket: [DEMO-11]
      tier: [regression]
    steps:
      - {endpoint: get-user, service: user, condition: not-found}
`},
		{"scenarios/product.yml", `# $schema: https://raw.githubusercontent.com/denisaditya0/gokata/main/scenario.schema.json
scenarios:
  - scenario: Get product
    service: product
    labels:
      fixture: [get-product]
      stage: [sit]
      ticket: [DEMO-20]
      tier: [smoke]
    steps:
      - {endpoint: get-product, service: product, condition: success}
`},
		{"tests/data/sit.yaml", `"get-post":
  post_id: "1"
"missing-post":
  post_id: "999"
"get-user":
  user_id: "1"
"missing-user":
  user_id: "999"
"get-product":
  product_id: "1"
`},
		{"tests/data/service/demo/sit.yaml", `"get-post":
  post_id: "1"
"missing-post":
  post_id: "999"
`},
		{"tests/data/service/user/sit.yaml", `"get-user":
  user_id: "1"
"missing-user":
  user_id: "999"
`},
		{"tests/data/service/product/sit.yaml", `"get-product":
  product_id: "1"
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
	"github.com/denisaditya0/gokata/httpx/request"
	"github.com/denisaditya0/gokata/validate"
	"github.com/denisaditya0/gokata/state"
)

// ExecuteGetPost calls a real API. The named condition and literal cases make
// the branches visible to gokata astx and gokata lint.
func (s Steps) ExecuteGetPost(condition string) {
	ctx := state.Ctx()
	path := "/posts/" + ctx.TDString("post_id")
	req, err := request.New("GET", path).Build()
	if err != nil {
		panic(err)
	}
	resp := httpx.ExecuteHTTPRequest(req)

	switch condition {
	case "success":
		validate.StatusCode(resp, 200)
		validate.JMESPathNotEmpty(resp.Body, "title")
	case "not-found":
		validate.StatusCode(resp, 404)
	}
}
`},
		{"tests/steps/service/user/init.go", `package user

import "github.com/denisaditya0/gokata/registry"

type Steps struct{ registry.Steps }

func init() {
	registry.RegisterServiceSteps("user", Steps{})
	registry.RegisterConditions("get-user", "success", "not-found")
}
`},
		{"tests/steps/service/user/get_user.go", `package user

import (
	"github.com/denisaditya0/gokata/httpx"
	"github.com/denisaditya0/gokata/httpx/request"
	"github.com/denisaditya0/gokata/validate"
	"github.com/denisaditya0/gokata/state"
)

func (s Steps) ExecuteGetUser(condition string) {
	ctx := state.Ctx()
	req, err := request.New("GET", "/users/"+ctx.TDString("user_id")).Build()
	if err != nil {
		panic(err)
	}
	resp := httpx.ExecuteHTTPRequest(req)
	switch condition {
	case "success":
		validate.StatusCode(resp, 200)
		validate.JMESPathNotEmpty(resp.Body, "firstName")
	case "not-found":
		validate.StatusCode(resp, 404)
	}
}
`},
		{"tests/steps/service/product/init.go", `package product

import "github.com/denisaditya0/gokata/registry"

type Steps struct{ registry.Steps }

func init() {
	registry.RegisterServiceSteps("product", Steps{})
	registry.RegisterConditions("get-product", "success")
}
`},
		{"tests/steps/service/product/get_product.go", `package product

import (
	"github.com/denisaditya0/gokata/httpx"
	"github.com/denisaditya0/gokata/httpx/request"
	"github.com/denisaditya0/gokata/validate"
	"github.com/denisaditya0/gokata/state"
)

func (s Steps) ExecuteGetProduct(condition string) {
	ctx := state.Ctx()
	req, err := request.New("GET", "/products/"+ctx.TDString("product_id")).Build()
	if err != nil {
		panic(err)
	}
	resp := httpx.ExecuteHTTPRequest(req)
	switch condition {
	case "success":
		validate.StatusCode(resp, 200)
		validate.JMESPathNotEmpty(resp.Body, "title")
	}
}
`},
		{"tests/hooks/hooks.go", `package hooks

import (
	"os"
	"strconv"

	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/httpx"
	"github.com/denisaditya0/gokata/registry"
	. "github.com/onsi/ginkgo/v2"
)

// Client concerns live here. Framework events, mode and fixtures are lazy;
// the guarded block only adds boundaries for direct ginkgo runs. The runner
// supplies them when it launches the suite.
var _ = SynchronizedBeforeSuite(
	func() []byte {
		if err := registry.ValidateServices("demo", "user", "product"); err != nil {
			Fail(err.Error())
		}
		return nil
	},
	func([]byte) {
		if events.Owner() != "runner" {
			if base := events.Path(); base != "" && GinkgoParallelProcess() > 1 {
				_ = os.Setenv("GOKATA_EVENTS_FILE", base+"."+strconv.Itoa(GinkgoParallelProcess()))
			}
			if GinkgoParallelProcess() == 1 {
				events.EmitEvent(events.EventSuiteStart, nil)
			}
		}
	},
)

var _ = SynchronizedAfterSuite(
	func() {
		httpx.CloseHTTPConnections()
		if events.Owner() != "runner" && GinkgoParallelProcess() != 1 {
			events.CloseEvents()
		}
	},
	func() {
		if events.Owner() != "runner" {
			events.EmitEvent(events.EventSuiteEnd, nil)
			events.CloseEvents()
			if base := events.Path(); base != "" {
				_ = events.Merge(base)
			}
		}
	},
)
`}, {"tests/scenarios/0_suite_test.go", `package features_test

import (
	"testing"

	_ "` + module + `/tests/hooks"
	_ "` + module + `/tests/steps/service/demo"
	_ "` + module + `/tests/steps/service/product"
	_ "` + module + `/tests/steps/service/user"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestFeatures(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Demo Suite")
}
`},
		{"README.md", `Demo client suite generated by gokata demo init.

Three services: demo (posts), user and product. Each has real GET keywords
against base_url plus Ginkgo registrations. Run them in parallel with the Ginkgo
CLI: ginkgo --procs=N ./tests/scenarios

Authoring is Go-authoritative (gokata.yml: authoring.source: go):
- There are no scenarios/*.yml files. gokata lint and gokata suite derive the
  static suite model from the RunScenarios registrations via AST.
- Labels are how you slice the suite; there is no separate suite file. Select a
  subset with --label-filter (e.g. tier/smoke), which stays parallel.
- tests/scenarios/generated_test.go holds the registrations. Edit it directly:
  it is the source, not a generated artifact. Ginkgo owns selection, parallel
  scheduling, retries and reporting. gokata gen remains for YAML-authored
  suites and is not needed here.

Test data:
- Put all fixtures in one tests/data/<env>.yaml. If that file is absent,
  tests/data/service/<service>/<env>.yaml files are merged instead.
- The default YAML provider selects a block by a fixture label, a data label,
  an explicit data: key, or the scenario name (in that order). These scenarios
  use fixture labels, so renaming the display name cannot break lookup. Register
  a custom state.DataProvider in a hook to load from a database or API instead.

Config (gokata.yml):
- service_base_urls gives each service its own base URL; a service without an
  entry falls back to base_url.
- The commented database: block shows a named SQL connection for dbx.Execute;
  ${VAR} in the DSN resolves from the environment or mounted secret files.
- retry_base, retry_max_delay and retry_jitter tune the retry backoff started
  by retry.

Keywords live in tests/steps/service/<service>/*.go. The named condition
parameter and its literal switch cases are the branches astx/lint see.
Assertions use validate.* so they work in real and scan modes; never put
raw Gomega in keyword code. Events and the SQLite store live under reports/
(and are gitignored); ad-hoc outputs should go there too.

Zed:
- .zed/tasks.json provides "gokata: lint suite" and "gokata: suite model"
  tasks; run them with task: spawn. The gokata CLI must be on PATH
  (go install github.com/denisaditya0/gokata/cmd/gokata@v1.4.4). This suite has
  no scenario YAML, so YAML schema completion does not apply.

Commands:
  go mod tidy
  gokata lint
  gokata suite
  GOKATA_MODE=scan DATA_ENV=sit go test ./tests/scenarios
  GOKATA_MODE=real DATA_ENV=sit go test ./tests/scenarios
`},
	}

	// Go-authoritative scaffold: render registrations from the authored YAML
	// definitions, then ship only the Go file.
	kept := make([]demoFile, 0, len(files))
	var authored []suite.Scenario
	for _, file := range files {
		if strings.HasPrefix(file.name, "scenarios/") && strings.HasSuffix(file.name, ".yml") {
			// Authoring YAML is not shipped in Go-authoritative suites; its
			// contents are rendered once into generated_test.go below.
			parsed, err := suite.ParseScenarioData([]byte(file.body))
			if err != nil {
				return nil, fmt.Errorf("%s: %w", file.name, err)
			}
			authored = append(authored, parsed...)
			continue
		}
		if strings.HasPrefix(file.name, "tests/scenarios/") &&
			strings.HasSuffix(file.name, "_test.go") &&
			file.name != "tests/scenarios/0_suite_test.go" {
			continue
		}
		kept = append(kept, file)
	}
	source, err := codegen.Scenarios(authored)
	if err != nil {
		return nil, err
	}
	registrations := strings.Replace(string(source),
		"// Code generated by gokata gen; DO NOT EDIT.",
		"// Suite registrations: authoring.source: go; edit this file.", 1)
	kept = append(kept, demoFile{"tests/scenarios/generated_test.go", registrations})
	return kept, nil
}
