// Package lint reports suite and keyword findings (DESIGN.md §4.3).
package lint

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/denisaditya0/gokata/astx"
	"github.com/denisaditya0/gokata/codegen"
	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/suite"
	"gopkg.in/yaml.v3"
)

type Severity string

const (
	Error   Severity = "error"
	Warning Severity = "warning"
)

type Finding struct {
	Code     string   `json:"code"`
	Severity Severity `json:"severity"`
	File     string   `json:"file,omitempty"`
	Line     int      `json:"line,omitempty"`
	Where    string   `json:"where,omitempty"`
	Message  string   `json:"message"`
}

type Report struct {
	Findings []Finding `json:"findings"`
	Errors   int       `json:"errors"`
	Warnings int       `json:"warnings"`
}

func (r *Report) add(f Finding) {
	if f.Severity == Error {
		r.Errors++
	} else {
		r.Warnings++
	}
	r.Findings = append(r.Findings, f)
}

// RunPaths loads the suite and keyword scan, then lints them with the config
// found by searching upward from the working directory.
func RunPaths(scenariosDir, stepsDir string) (*Report, error) {
	cfg, err := config.Load("")
	if err != nil {
		return nil, err
	}
	return RunPathsWithConfig(scenariosDir, stepsDir, cfg)
}

// RunPathsWithConfig is RunPaths with an explicit config.
func RunPathsWithConfig(scenariosDir, stepsDir string, cfg *config.Config) (*Report, error) {
	root := filepath.Dir(filepath.Clean(scenariosDir))
	scenarios, err := suite.LoadAuthored(cfg.Authoring.Source, scenariosDir,
		filepath.Join(root, "tests", "scenarios"))
	if err != nil {
		return nil, err
	}
	scan, err := astx.ScanDir(stepsDir)
	if err != nil {
		return nil, err
	}
	report := Run(suite.BuildModel(scenarios), scan, cfg)
	if cfg.Data.Source != "hooks" {
		dataDir := filepath.Join(root, "tests", "data")
		blocks := loadDataBlocks(dataDir)
		keys := make(map[string]bool, len(blocks))
		for name := range blocks {
			keys[name] = true
		}
		checkDataKeys(report, scenarios, keys, dataDir)
		checkFixtureReads(report, scenarios, scan, keys)
		checkKeywordFixtures(report, scenarios, scan, blocks)
	}
	if cfg.Authoring.Source == "go" {
		return report, nil // no YAML/Go drift to check
	}
	genPath := filepath.Join(root, "tests", "scenarios", "generated_test.go")
	if _, err := os.Stat(genPath); err == nil {
		checkGeneratedDrift(report, scenarios, genPath)
	} else {
		checkRegistrationDrift(report, scenarios, filepath.Join(root, "tests", "scenarios"))
	}
	return report, nil
}

// checkGeneratedDrift compares the whole rendered file, so edits to data,
// labels, steps, serial or service are caught, not just renamed scenarios.
func checkGeneratedDrift(report *Report, scenarios []suite.Scenario, genPath string) {
	actual, err := os.ReadFile(genPath)
	if err != nil {
		report.add(Finding{
			Code: "W107", Severity: Warning, Where: filepath.Base(genPath),
			Message: "generated registrations missing; run gokata gen",
		})
		return
	}
	packageName := generatedPackage(actual)
	expected, err := codegen.ScenariosWithPackage(scenarios, packageName)
	if err != nil || !bytes.Equal(expected, actual) {
		report.add(Finding{
			Code: "W107", Severity: Warning, Where: filepath.Base(genPath),
			Message: "scenario YAML differs from generated registrations; run gokata gen",
		})
	}
}

func generatedPackage(source []byte) string {
	file, err := parser.ParseFile(token.NewFileSet(), "generated_test.go", source, parser.PackageClauseOnly)
	if err != nil || file.Name == nil || file.Name.Name == "" {
		return "features_test"
	}
	return file.Name.Name
}

// checkRegistrationDrift is the name-based fallback for older suites that have
// no generated file. New suites use checkGeneratedDrift for full parity.
func checkRegistrationDrift(report *Report, scenarios []suite.Scenario, goDir string) {
	if _, err := os.Stat(goDir); err != nil {
		return // no Go registration directory in this suite
	}
	registered := registeredScenarios(goDir)
	authored := map[string]bool{}
	for _, sc := range scenarios {
		authored[sc.Name] = true
		if !registered[sc.Name] {
			report.add(Finding{
				Code: "W107", Severity: Warning, Where: sc.Name,
				Message: "scenario is not registered by RunScenarios in tests/scenarios",
			})
		}
	}
	for name := range registered {
		if !authored[name] {
			report.add(Finding{
				Code: "W107", Severity: Warning, Where: name,
				Message: "RunScenarios registration has no matching scenario YAML",
			})
		}
	}
}

func registeredScenarios(dir string) map[string]bool {
	out := map[string]bool{}
	paths, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	for _, path := range paths {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			continue
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch fun := call.Fun.(type) {
			case *ast.SelectorExpr:
				if fun.Sel.Name != "RunScenarios" {
					return true
				}
			case *ast.Ident:
				if fun.Name != "RunScenarios" {
					return true
				}
			default:
				return true
			}
			for _, arg := range call.Args {
				ast.Inspect(arg, func(inner ast.Node) bool {
					kv, ok := inner.(*ast.KeyValueExpr)
					if !ok {
						return true
					}
					key, ok := kv.Key.(*ast.Ident)
					if !ok || key.Name != "Name" {
						return true
					}
					lit, ok := kv.Value.(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						return false
					}
					if name, err := strconv.Unquote(lit.Value); err == nil {
						out[name] = true
					}
					return false
				})
			}
			return true
		})
	}
	return out
}

// loadDataBlocks collects every fixture block from every env file, keyed by
// block name (the value a scenario selects) and holding the block's keys.
func loadDataBlocks(dataDir string) map[string]map[string]bool {
	blocks := map[string]map[string]bool{}
	_ = filepath.WalkDir(dataDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".yaml" && ext != ".yml" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		var doc map[string]any
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			return nil
		}
		for name, value := range doc {
			set := blocks[name]
			if set == nil {
				set = map[string]bool{}
				blocks[name] = set
			}
			if fields, ok := value.(map[string]any); ok {
				for key := range fields {
					set[key] = true
				}
			}
		}
		return nil
	})
	return blocks
}

// scenarioBlock resolves the block a scenario selects, in provider order:
// fixture label, data label, explicit data key, then the scenario name. A
// missing block falls through, matching state.YAMLProvider.
func scenarioBlock(sc suite.Scenario, blocks map[string]map[string]bool) map[string]bool {
	for _, name := range []string{firstLabel(sc.Labels, "fixture"), firstLabel(sc.Labels, "data"), sc.Data, sc.Name} {
		if name == "" {
			continue
		}
		if block, ok := blocks[name]; ok {
			return block
		}
	}
	return nil
}

func firstLabel(labels map[string][]string, name string) string {
	if len(labels[name]) == 0 {
		return ""
	}
	return labels[name][0]
}

// checkKeywordFixtures reports a TD* key no scenario can provide (K004). A
// suite whose scenarios select no block is fixture-less (hooks own the data)
// and gets W104 instead, so K004 never fires on a suite with no fixtures.
func checkKeywordFixtures(report *Report, scenarios []suite.Scenario, scan *astx.Scan, blocks map[string]map[string]bool) {
	provided := map[string]bool{}
	for _, sc := range scenarios {
		for key := range scenarioBlock(sc, blocks) {
			provided[key] = true
		}
	}
	if len(provided) == 0 {
		return
	}
	for _, kw := range scan.Keywords {
		where := kw.Service + "/" + kw.Endpoint
		file, line := splitSource(kw.Source)
		for _, key := range kw.Fixtures {
			if provided[key] {
				continue
			}
			report.add(Finding{Code: "K004", Severity: Error, File: file, Line: line, Where: where,
				Message: fmt.Sprintf("requires fixture key %q but no scenario's data provides it", key)})
		}
	}
}

// checkDataKeys keeps scenarios minimal: a data: key or fixture/data label
// only has to name a fixture present in some env file.
func checkDataKeys(report *Report, scenarios []suite.Scenario, keys map[string]bool, dataDir string) {
	for _, sc := range scenarios {
		for _, namespace := range []string{"fixture", "data"} {
			for _, key := range sc.Labels[namespace] {
				if keys[key] {
					continue
				}
				report.add(Finding{
					Code: "W106", Severity: Warning, Where: sc.Name,
					Message: fmt.Sprintf("fixture key %q not found in %s", key, dataDir),
				})
			}
		}
		if sc.Data != "" && !keys[sc.Data] {
			report.add(Finding{
				Code: "W103", Severity: Warning, Where: sc.Name,
				Message: fmt.Sprintf("data key %q not found in %s", sc.Data, dataDir),
			})
		}
	}
}

// checkFixtureReads warns when TD* is read without an explicit selector and
// without the scenario-name fallback block, so a rename cannot silently empty
// the fixture.
func checkFixtureReads(report *Report, scenarios []suite.Scenario, scan *astx.Scan, keys map[string]bool) {
	keywords := indexKeywords(scan)
	for _, sc := range scenarios {
		if sc.Data != "" || len(sc.Labels["fixture"]) > 0 || len(sc.Labels["data"]) > 0 || keys[sc.Name] {
			continue
		}
		reads := false
		for _, group := range scenarioStepGroups(sc) {
			for _, st := range group.steps {
				kw, ok := keywords[key(st.Service, st.Endpoint)]
				if ok && len(fixturesFor(kw, st.Condition)) > 0 {
					reads = true
					break
				}
			}
			if reads {
				break
			}
		}
		if reads {
			report.add(Finding{
				Code: "W104", Severity: Warning, Where: sc.Name,
				Message: "reads test data (TD*) but selects no fixture: set data:, add a fixture/data label, or name a fixture block after the scenario",
			})
		}
	}
}

func fixturesFor(kw astx.Keyword, condition string) []string {
	for _, b := range kw.Branches {
		if b.Condition == condition {
			return b.Fixtures
		}
	}
	return kw.Fixtures
}

// Run applies the K-series to the keyword scan and the E/W-series to the
// scenario model.
func Run(model suite.Model, scan *astx.Scan, cfg *config.Config) *Report {
	r := &Report{}
	keywords := indexKeywords(scan)

	for _, f := range scan.Findings {
		sev := Warning
		if f.Code == "K006" {
			sev = Error
		}
		r.add(Finding{Code: f.Code, Severity: sev, File: f.File, Line: f.Line, Message: f.Message})
	}

	used, usedConditions := referencedKeywords(model)

	serviceKeywords := map[string]bool{}
	for _, kw := range scan.Keywords {
		serviceKeywords[kw.Service] = true
	}
	for _, service := range scan.Services {
		if serviceKeywords[service] {
			continue
		}
		r.add(Finding{Code: "K005", Severity: Error, Where: service,
			Message: fmt.Sprintf("service %q registers no keywords; add an Execute* method or remove the directory", service)})
	}

	for _, kw := range scan.Keywords {
		where := kw.Service + "/" + kw.Endpoint
		file, line := splitSource(kw.Source)

		if !used[key(kw.Service, kw.Endpoint)] {
			r.add(Finding{Code: "K002", Severity: Warning, File: file, Line: line, Where: where,
				Message: "keyword is not referenced by any scenario"})
		}
		for _, declared := range kw.Declared {
			if !contains(kw.Conditions, declared) {
				r.add(Finding{Code: "K001", Severity: Error, File: file, Line: line, Where: where,
					Message: fmt.Sprintf("declared condition %q has no implemented branch", declared)})
			}
		}
		for _, b := range kw.Branches {
			if b.Condition == "default" {
				continue
			}
			if !usedConditions[key(kw.Service, kw.Endpoint, b.Condition)] {
				r.add(Finding{Code: "K008", Severity: Warning, File: file, Line: firstLine(b.Asserts),
					Where: where, Message: fmt.Sprintf("condition %q is not referenced by any scenario", b.Condition)})
			}
		}
	}

	read := map[string]bool{}
	for _, kw := range scan.Keywords {
		for _, b := range kw.Branches {
			for _, k := range b.Requires {
				read[k] = true
			}
		}
		for _, k := range kw.Requires {
			read[k] = true
		}
	}
	for _, kw := range scan.Keywords {
		where := kw.Service + "/" + kw.Endpoint
		file, line := splitSource(kw.Source)
		for _, p := range kw.Produces {
			if !read[p] {
				r.add(Finding{Code: "K003", Severity: Warning, File: file, Line: line, Where: where,
					Message: fmt.Sprintf("produces %q but no keyword reads it", p)})
			}
		}
	}

	seen := map[string]bool{}
	for _, sc := range model.Scenarios {
		if seen[sc.Name] {
			r.add(Finding{Code: "E005", Severity: Error, Where: sc.Name,
				Message: "duplicate scenario name"})
		}
		seen[sc.Name] = true

		if len(sc.Labels) == 0 {
			r.add(Finding{Code: "W101", Severity: Warning, Where: sc.Name,
				Message: "scenario declares no labels; it will never match a run filter"})
		}
		if cfg != nil {
			for _, msg := range cfg.CheckLabels(sc.Labels) {
				r.add(Finding{Code: "E006", Severity: Error, Where: sc.Name, Message: msg})
			}
		}

		checkScenario(r, sc, keywords)
	}

	// Cross-namespace label value collision: gokata flattens every namespace into
	// bare Ginkgo labels, so a value used in two namespaces makes
	// --label-filter=<value> select both. Warn so the collision is visible.
	valueNamespaces := map[string]map[string]bool{}
	for _, sc := range model.Scenarios {
		for ns, vals := range sc.Labels {
			for _, v := range vals {
				if valueNamespaces[v] == nil {
					valueNamespaces[v] = map[string]bool{}
				}
				valueNamespaces[v][ns] = true
			}
		}
	}
	for value, namespaces := range valueNamespaces {
		if len(namespaces) < 2 {
			continue
		}
		names := make([]string, 0, len(namespaces))
		for ns := range namespaces {
			names = append(names, ns)
		}
		sort.Strings(names)
		for _, sc := range model.Scenarios {
			for ns := range namespaces {
				for _, v := range sc.Labels[ns] {
					if v != value {
						continue
					}
					r.add(Finding{Code: "W110", Severity: Warning, Where: sc.Name,
						Message: fmt.Sprintf("label value %q is used in multiple namespaces (%s); --label-filter selects both",
							value, strings.Join(names, ", "))})
				}
			}
		}
	}

	sort.SliceStable(r.Findings, func(i, j int) bool {
		if r.Findings[i].File != r.Findings[j].File {
			return r.Findings[i].File < r.Findings[j].File
		}
		return r.Findings[i].Line < r.Findings[j].Line
	})
	return r
}

type stepGroup struct {
	prefix string
	steps  []suite.Step
}

func scenarioStepGroups(sc suite.Scenario) []stepGroup {
	return []stepGroup{
		{"before step", sc.Before},
		{"step", sc.Steps},
		{"after step", sc.After},
		{"defer step", sc.Defer},
	}
}

func checkScenario(r *Report, sc suite.Scenario, keywords map[string]astx.Keyword) {
	available := map[string]bool{}
	services := map[string]bool{}
	for _, kw := range keywords {
		services[kw.Service] = true
	}

	for _, group := range scenarioStepGroups(sc) {
		for i, st := range group.steps {
			where := fmt.Sprintf("%s %d", group.prefix, i+1)
			kw, ok := keywords[key(st.Service, st.Endpoint)]
			if !ok {
				if services[st.Service] {
					r.add(Finding{Code: "E002", Severity: Error, Where: sc.Name,
						Message: fmt.Sprintf("%s: service %q has no endpoint %q", where, st.Service, st.Endpoint)})
				} else {
					r.add(Finding{Code: "E001", Severity: Error, Where: sc.Name,
						Message: fmt.Sprintf("%s: unknown service %q", where, st.Service)})
				}
				continue
			}
			conditions := kw.EffectiveConditions()
			if !contains(conditions, st.Condition) {
				r.add(Finding{Code: "E003", Severity: Error, Where: sc.Name,
					Message: fmt.Sprintf("%s: %s/%s has no condition %q; supported: %s",
						where, st.Service, st.Endpoint, st.Condition, strings.Join(conditions, ", "))})
				continue
			}

			requires, produces := flowFor(kw, st.Condition)
			for _, k := range requires {
				if available[k] {
					continue
				}
				if !producedAnywhere(keywords, k) {
					r.add(Finding{Code: "E004", Severity: Error, Where: sc.Name,
						Message: fmt.Sprintf("%s requires context key %q but no keyword produces it", where, k)})
					continue
				}
				r.add(Finding{Code: "W105", Severity: Warning, Where: sc.Name,
					Message: fmt.Sprintf("%s reads context key %q before any step in this scenario produces it", where, k)})
			}
			for _, k := range produces {
				available[k] = true
			}
		}
	}
}

func flowFor(kw astx.Keyword, condition string) (requires, produces []string) {
	for _, b := range kw.Branches {
		if b.Condition == condition {
			return b.Requires, b.Produces
		}
	}
	return kw.Requires, kw.Produces
}

func producedAnywhere(keywords map[string]astx.Keyword, k string) bool {
	for _, kw := range keywords {
		for _, p := range kw.Produces {
			if p == k {
				return true
			}
		}
	}
	return false
}

func indexKeywords(scan *astx.Scan) map[string]astx.Keyword {
	out := map[string]astx.Keyword{}
	for _, kw := range scan.Keywords {
		out[key(kw.Service, kw.Endpoint)] = kw
	}
	return out
}

func referencedKeywords(model suite.Model) (used, usedConditions map[string]bool) {
	used = map[string]bool{}
	usedConditions = map[string]bool{}
	for _, sc := range model.Scenarios {
		for _, group := range scenarioStepGroups(sc) {
			for _, st := range group.steps {
				used[key(st.Service, st.Endpoint)] = true
				usedConditions[key(st.Service, st.Endpoint, st.Condition)] = true
			}
		}
	}
	return used, usedConditions
}

func key(parts ...string) string { return strings.Join(parts, "\x00") }

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func splitSource(source string) (string, int) {
	return astx.ParseSource(source)
}

func firstLine(asserts []astx.Assert) int {
	if len(asserts) > 0 {
		return asserts[0].Line
	}
	return 0
}
