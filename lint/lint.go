// Package lint reports suite and keyword findings (DESIGN.md §4.3).
package lint

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/denisaditya0/gokata/astx"
	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/suite"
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
	scenarios, err := suite.LoadScenarioDir(scenariosDir)
	if err != nil {
		return nil, err
	}
	scan, err := astx.ScanDir(stepsDir)
	if err != nil {
		return nil, err
	}
	return Run(suite.BuildModel(scenarios), scan, cfg), nil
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

	sort.SliceStable(r.Findings, func(i, j int) bool {
		if r.Findings[i].File != r.Findings[j].File {
			return r.Findings[i].File < r.Findings[j].File
		}
		return r.Findings[i].Line < r.Findings[j].Line
	})
	return r
}

func checkScenario(r *Report, sc suite.Scenario, keywords map[string]astx.Keyword) {
	available := map[string]bool{}
	services := map[string]bool{}
	for _, kw := range keywords {
		services[kw.Service] = true
	}

	for i, st := range sc.Steps {
		kw, ok := keywords[key(st.Service, st.Endpoint)]
		if !ok {
			if services[st.Service] {
				r.add(Finding{Code: "E002", Severity: Error, Where: sc.Name,
					Message: fmt.Sprintf("step %d: service %q has no endpoint %q", i+1, st.Service, st.Endpoint)})
			} else {
				r.add(Finding{Code: "E001", Severity: Error, Where: sc.Name,
					Message: fmt.Sprintf("step %d: unknown service %q", i+1, st.Service)})
			}
			continue
		}
		if !contains(kw.Conditions, st.Condition) {
			r.add(Finding{Code: "E003", Severity: Error, Where: sc.Name,
				Message: fmt.Sprintf("step %d: %s/%s has no condition %q; supported: %s",
					i+1, st.Service, st.Endpoint, st.Condition, strings.Join(kw.Conditions, ", "))})
			continue
		}

		requires, produces := flowFor(kw, st.Condition)
		for _, k := range requires {
			if available[k] {
				continue
			}
			if !producedAnywhere(keywords, k) {
				r.add(Finding{Code: "E004", Severity: Error, Where: sc.Name,
					Message: fmt.Sprintf("step %d requires context key %q but no keyword produces it", i+1, k)})
				continue
			}
			r.add(Finding{Code: "W105", Severity: Warning, Where: sc.Name,
				Message: fmt.Sprintf("step %d reads context key %q before any step in this scenario produces it", i+1, k)})
		}
		for _, k := range produces {
			available[k] = true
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
		for _, st := range sc.Steps {
			used[key(st.Service, st.Endpoint)] = true
			usedConditions[key(st.Service, st.Endpoint, st.Condition)] = true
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
	i := strings.LastIndex(source, ":")
	if i < 0 {
		return source, 0
	}
	line, err := strconv.Atoi(source[i+1:])
	if err != nil {
		return source, 0
	}
	return source[:i], line
}

func firstLine(asserts []astx.Assert) int {
	if len(asserts) > 0 {
		return asserts[0].Line
	}
	return 0
}
