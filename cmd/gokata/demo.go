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
    dsn: reports/demo.db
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
		{"scenarios/user.yml", `# $schema: https://raw.githubusercontent.com/denisaditya0/gokata/main/scenario.schema.json
scenarios:
  - scenario: Get user
    service: user
    data: get-user
    labels:
      stage: [sit]
      ticket: [DEMO-10]
      tier: [smoke]
    steps:
      - {endpoint: get-user, service: user, condition: success}

  - scenario: Get missing user
    service: user
    data: missing-user
    labels:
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
    data: get-product
    labels:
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
	"github.com/denisaditya0/gokata/state"
)

func (s Steps) ExecuteGetUser(condition string) {
	ctx := state.Ctx()
	resp := httpx.ExecuteHTTPRequest(httpx.BuildRequest("GET", "/users/"+ctx.TDString("user_id"), nil))
	switch condition {
	case "success":
		httpx.ValidateStatusCode(resp, 200)
		httpx.ValidateJMESPathNotEmpty(resp.Body, "firstName")
	case "not-found":
		httpx.ValidateStatusCode(resp, 404)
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
	"github.com/denisaditya0/gokata/state"
)

func (s Steps) ExecuteGetProduct(condition string) {
	ctx := state.Ctx()
	resp := httpx.ExecuteHTTPRequest(httpx.BuildRequest("GET", "/products/"+ctx.TDString("product_id"), nil))
	switch condition {
	case "success":
		httpx.ValidateStatusCode(resp, 200)
		httpx.ValidateJMESPathNotEmpty(resp.Body, "title")
	}
}
`},
		{"tests/hooks/hooks.go", `package hooks

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/denisaditya0/gokata/checks"
	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/httpx"
	"github.com/denisaditya0/gokata/registry"
	"github.com/denisaditya0/gokata/state"
	. "github.com/onsi/ginkgo/v2"
)

var _ = SynchronizedBeforeSuite(
	func() []byte {
		registry.ValidateServices("demo", "user", "product")
		return nil
	},
	func(data []byte) {
		checks.InitMode()
		base := events.Path()
		proc := GinkgoParallelProcess()
		if base != "" && proc > 1 {
			os.Setenv("GOKATA_EVENTS_FILE", base+"."+strconv.Itoa(proc))
		}
		events.InitEvents()
		if proc == 1 {
			events.EmitEvent(events.EventSuiteStart, map[string]interface{}{
				"mode": os.Getenv("DATA_MODE"), "name": os.Getenv("DATA_NAME"), "env": os.Getenv("DATA_ENV"),
			})
		}
		if len(data) > 0 {
			state.ParseTestData(data)
		}
		env := os.Getenv("DATA_ENV")
		if env == "" {
			return
		}
		// One file for the whole suite, or per-service files merged together.
		single := filepath.Join(state.ProjectRoot(), "tests", "data", env+".yaml")
		if raw, err := os.ReadFile(single); err == nil {
			state.ParseTestData(raw)
			return
		}
		for _, service := range []string{"demo", "product", "user"} {
			path := fmt.Sprintf("tests/data/service/%s/%s.yaml", service, env)
			state.ParseTestData(state.ReadTestDataFile(path))
		}
	},
)

var _ = SynchronizedAfterSuite(
	func() {
		// Workers flush here; process 1 stays open to close the timeline after
		// the barrier, when every worker has finished.
		if GinkgoParallelProcess() != 1 {
			events.CloseEvents()
		}
		httpx.CloseHTTPConnections()
	},
	func() {
		events.EmitEvent(events.EventSuiteEnd, nil)
		events.CloseEvents()
		if base := events.Path(); base != "" {
			mergeEvents(base)
		}
	},
)

type eventLine struct {
	at   time.Time
	text string
}

func mergeEvents(base string) {
	paths := []string{base}
	for i := 2; i <= 64; i++ {
		part := base + "." + strconv.Itoa(i)
		if _, err := os.Stat(part); err == nil {
			paths = append(paths, part)
		}
	}
	lines := []eventLine{}
	unread := map[string]bool{}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			fmt.Printf("demo: read %s: %v\n", path, err)
			unread[path] = true
			continue
		}
		for _, text := range strings.Split(string(raw), "\n") {
			if strings.TrimSpace(text) == "" {
				continue
			}
			var record events.Record
			if err := json.Unmarshal([]byte(text), &record); err != nil {
				continue
			}
			at, _ := time.Parse(time.RFC3339Nano, record.Timestamp)
			lines = append(lines, eventLine{at, text})
		}
	}
	sort.Slice(lines, func(i, j int) bool { return lines[i].at.Before(lines[j].at) })
	var merged strings.Builder
	for _, line := range lines {
		merged.WriteString(line.text + "\n")
	}
	if err := os.WriteFile(base, []byte(merged.String()), 0644); err != nil {
		fmt.Printf("demo: merge events: %v\n", err)
		return
	}
	for _, path := range paths[1:] {
		if unread[path] {
			continue
		}
		if err := os.Remove(path); err != nil {
			fmt.Printf("demo: remove %s: %v\n", path, err)
		}
	}
}
`},
		{"tests/scenarios/0_suite_test.go", `package features_test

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
		{"tests/scenarios/user_test.go", `package features_test

import (
	"github.com/denisaditya0/gokata/suite"
	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("User", Label("user"), func() {
	suite.RunScenarios("user", []suite.Scenario{
		{
			Name: "Get user",
			Data: "get-user",
			Labels: map[string][]string{
				"stage": {"sit"}, "ticket": {"DEMO-10"}, "tier": {"smoke"},
			},
			Steps: []suite.Step{{Endpoint: "get-user", Service: "user", Condition: "success"}},
		},
		{
			Name: "Get missing user",
			Data: "missing-user",
			Labels: map[string][]string{
				"stage": {"sit"}, "ticket": {"DEMO-11"}, "tier": {"regression"},
			},
			Steps: []suite.Step{{Endpoint: "get-user", Service: "user", Condition: "not-found"}},
		},
	})
})
`},
		{"tests/scenarios/product_test.go", `package features_test

import (
	"github.com/denisaditya0/gokata/suite"
	. "github.com/onsi/ginkgo/v2"
)

var _ = Describe("Product", Label("product"), func() {
	suite.RunScenarios("product", []suite.Scenario{
		{
			Name: "Get product",
			Data: "get-product",
			Labels: map[string][]string{
				"stage": {"sit"}, "ticket": {"DEMO-20"}, "tier": {"smoke"},
			},
			Steps: []suite.Step{{Endpoint: "get-product", Service: "product", Condition: "success"}},
		},
	})
})
`},
		{"README.md", `Demo client suite generated by gokata demo init.

Three services: demo (posts), user and product. Each has real GET keywords
against base_url plus authoring YAML and Ginkgo registrations. Run them in
parallel with the Ginkgo CLI: ginkgo --procs=N ./tests/scenarios

Two authoring surfaces, both describing the same scenarios:
- scenarios/*.yml is authoring DATA. gokata lint and gokata suite read it
  to build and check the static suite model. Nothing executes this YAML.
- tests/scenarios/*.go registers the same scenarios with Ginkgo. Ginkgo owns
  selection, parallel scheduling, retries and reporting. Keep both in sync.

Test data:
- Put all fixtures in one tests/data/<env>.yaml, or split them across
  tests/data/service/<service>/<env>.yaml files (they are merged).
- A scenario's data: key selects its block; renaming the display name cannot
  break fixture lookup.

Keywords live in tests/steps/service/<service>/*.go. The named condition
parameter and its literal switch cases are the branches astx/lint see.
Assertions use httpx.Validate* so they work in real and scan modes; never put
raw Gomega in keyword code. Events and the SQLite store live under reports/
(and are gitignored); ad-hoc outputs should go there too.

Commands:
  go mod tidy
  gokata lint
  gokata suite
  GOKATA_MODE=scan DATA_ENV=sit go test ./tests/scenarios
  GOKATA_MODE=real DATA_ENV=sit go test ./tests/scenarios
`},
	}
}
