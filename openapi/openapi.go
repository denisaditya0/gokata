// Package openapi turns an OpenAPI document into scenario scaffolds. It stops
// at scenarios: keywords stay client code, so an operation whose endpoint is
// not registered is reported, never invented.
package openapi

import (
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/denisaditya0/gokata/suite"
)

// Operation is one method/path pair reduced to what a scenario needs.
type Operation struct {
	Method    string
	Path      string
	Endpoint  string
	Name      string
	Condition string // empty when the operation declares no success response
}

// Spec is a parsed document, ordered by path then method.
type Spec struct {
	Operations []Operation
}

var methods = map[string]bool{
	"get": true, "post": true, "put": true, "patch": true,
	"delete": true, "head": true, "options": true, "trace": true,
}

type rawSpec struct {
	Paths map[string]map[string]yaml.Node `yaml:"paths"`
}

type rawOperation struct {
	OperationID string         `yaml:"operationId"`
	Summary     string         `yaml:"summary"`
	Responses   map[string]any `yaml:"responses"`
}

// Load parses an OpenAPI 3 document (JSON or YAML). Only paths, operationId,
// summary and response codes are read.
func Load(data []byte) (Spec, error) {
	var raw rawSpec
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return Spec{}, fmt.Errorf("openapi: parse: %w", err)
	}
	if len(raw.Paths) == 0 {
		return Spec{}, fmt.Errorf("openapi: no paths")
	}
	paths := make([]string, 0, len(raw.Paths))
	for path := range raw.Paths {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	spec := Spec{}
	for _, path := range paths {
		for method, node := range raw.Paths[path] {
			lower := strings.ToLower(method)
			if !methods[lower] {
				continue
			}
			var op rawOperation
			if err := node.Decode(&op); err != nil {
				return Spec{}, fmt.Errorf("openapi: %s %s: %w", strings.ToUpper(lower), path, err)
			}
			spec.Operations = append(spec.Operations, Operation{
				Method:    strings.ToUpper(lower),
				Path:      path,
				Endpoint:  endpoint(lower, path, op.OperationID),
				Name:      name(lower, path, op.Summary),
				Condition: condition(op.Responses),
			})
		}
	}
	sort.SliceStable(spec.Operations, func(i, j int) bool {
		if spec.Operations[i].Path != spec.Operations[j].Path {
			return spec.Operations[i].Path < spec.Operations[j].Path
		}
		return spec.Operations[i].Method < spec.Operations[j].Method
	})
	if len(spec.Operations) == 0 {
		return Spec{}, fmt.Errorf("openapi: no HTTP operations")
	}
	return spec, nil
}

// Build produces one success scenario per operation. Unknown endpoints are
// still scaffolded (that is the point) but reported as findings; --strict
// turns findings into a failing exit.
func Build(operations []Operation, service string, known func(endpoint string) bool) ([]suite.Scenario, []string) {
	scenarios := []suite.Scenario{}
	findings := []string{}
	seen := map[string]int{}
	for _, op := range operations {
		if op.Condition == "" {
			findings = append(findings, fmt.Sprintf("%s %s: no 2xx response", op.Method, op.Path))
			continue
		}
		if known != nil && !known(op.Endpoint) {
			findings = append(findings, fmt.Sprintf("%s %s: endpoint %q is not in the keyword registry", op.Method, op.Path, op.Endpoint))
		}
		unique := op.Name
		if n := seen[unique]; n > 0 {
			seen[unique] = n + 1
			unique = fmt.Sprintf("%s (%d)", unique, n+1)
		} else {
			seen[unique] = 1
		}
		scenarios = append(scenarios, suite.Scenario{
			Name:    unique,
			Service: service,
			Steps: []suite.Step{{
				Endpoint:  op.Endpoint,
				Service:   service,
				Condition: op.Condition,
			}},
		})
	}
	return scenarios, findings
}

// condition maps the first 2xx response to the success condition. Negative
// cases need a human, because a generated "not found" step tests nothing real
// until fixtures exist.
func condition(responses map[string]any) string {
	for code := range responses {
		if strings.HasPrefix(code, "2") {
			return "success"
		}
	}
	return ""
}

func endpoint(method, path, operationID string) string {
	if operationID != "" {
		return operationID
	}
	slug := strings.Trim(strings.NewReplacer("{", "", "}", "", "/", "-").Replace(path), "-")
	slug = strings.ReplaceAll(slug, "--", "-")
	if slug == "" {
		slug = "root"
	}
	return method + "-" + slug
}

func name(method, path, summary string) string {
	if summary = strings.TrimSpace(summary); summary != "" {
		return summary
	}
	return method + " " + path
}

// File is the authored YAML shape.
type File struct {
	Scenarios []suite.Scenario `yaml:"scenarios"`
}

// Marshal renders scenarios as a scenarios/*.yml body.
func Marshal(scenarios []suite.Scenario) ([]byte, error) {
	return yaml.Marshal(File{Scenarios: scenarios})
}
