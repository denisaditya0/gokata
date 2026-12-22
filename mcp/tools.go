package mcp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/denisaditya0/gokata/astx"
	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/lint"
	"github.com/denisaditya0/gokata/report"
	"github.com/denisaditya0/gokata/serve"
	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/trend"
)

// Server holds the surfaces the five tools call. A nil Runner makes the run
// tools return a readable error instead of ending the MCP session.
type Server struct {
	Store        store.Store
	Runner       serve.Runner
	ScenariosDir string
	StepsDir     string
	ConfigPath   string
	Version      string
}

func toolDescriptors() []toolDescriptor {
	return []toolDescriptor{
		{
			Name:        "list_steps",
			Description: "List authored keywords: service/endpoint, conditions, dataflow and source position.",
			InputSchema: objectSchema(map[string]any{
				"service": map[string]any{"type": "string", "description": "Only keywords for this service."},
			}),
		},
		{
			Name:        "validate",
			Description: "Parse scenarios and run the static K/E/W lint passes. Errors mean the suite is not runnable.",
			InputSchema: objectSchema(nil),
		},
		{
			Name:        "dry_run",
			Description: "Rehearse a suite with stubbed network; assertions are recorded, not enforced. No lint is implied.",
			InputSchema: objectSchema(map[string]any{
				"filter": map[string]any{"type": "string", "description": "Ginkgo label filter."},
			}),
		},
		{
			Name:        "trigger_run",
			Description: "Execute the built suite binary with real network access.",
			InputSchema: objectSchema(map[string]any{
				"filter": map[string]any{"type": "string", "description": "Ginkgo label filter."},
				"procs":  map[string]any{"type": "integer", "description": "Ginkgo parallelism."},
			}),
		},
		{
			Name:        "get_report",
			Description: "Render a finished run from the store, defaulting to the most recent run.",
			InputSchema: objectSchema(map[string]any{
				"runId":  map[string]any{"type": "string", "description": "Run id; omit for the most recent run."},
				"format": map[string]any{"type": "string", "enum": report.Formats()},
			}),
		},
		{
			Name:        "get_flakes",
			Description: "Find scenarios that both passed and failed across recent runs.",
			InputSchema: objectSchema(map[string]any{
				"window":  map[string]any{"type": "integer", "description": "Recent runs to scan (default 20, max 1000)."},
				"minRuns": map[string]any{"type": "integer", "description": "Runs a scenario must appear in (default 3)."},
				"labels":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Filters as namespace:value."},
			}),
		},
	}
}

func objectSchema(properties map[string]any) map[string]any {
	if properties == nil {
		properties = map[string]any{}
	}
	return map[string]any{"type": "object", "properties": properties}
}

func (s *Server) callTool(params callParams) toolResult {
	switch params.Name {
	case "list_steps":
		text, failed := s.listSteps(params.Arguments)
		return resultText(text, failed)
	case "validate":
		text, failed := s.validate()
		return resultText(text, failed)
	case "dry_run":
		text, failed := s.startRun("dry", params.Arguments)
		return resultText(text, failed)
	case "trigger_run":
		text, failed := s.startRun("real", params.Arguments)
		return resultText(text, failed)
	case "get_report":
		text, failed := s.getReport(params.Arguments)
		return resultText(text, failed)
	case "get_flakes":
		text, failed := s.getFlakes(params.Arguments)
		return resultText(text, failed)
	default:
		return resultText(fmt.Sprintf("unknown tool %q; try tools/list", params.Name), true)
	}
}

func (s *Server) listSteps(arguments json.RawMessage) (string, bool) {
	var params struct {
		Service string `json:"service"`
	}
	if len(arguments) > 0 {
		if err := json.Unmarshal(arguments, &params); err != nil {
			return "list_steps: " + err.Error(), true
		}
	}
	scan, err := astx.ScanDir(s.StepsDir)
	if err != nil {
		return "list_steps: " + err.Error(), true
	}
	var out strings.Builder
	for _, kw := range scan.Keywords {
		if params.Service != "" && kw.Service != params.Service {
			continue
		}
		fmt.Fprintf(&out, "%s/%s\n", kw.Service, kw.Endpoint)
		fmt.Fprintf(&out, "  conditions: %s\n", strings.Join(kw.EffectiveConditions(), ", "))
		fmt.Fprintf(&out, "  requires: [%s]  produces: [%s]\n", strings.Join(kw.Requires, ", "), strings.Join(kw.Produces, ", "))
		fmt.Fprintf(&out, "  source: %s\n\n", kw.Source)
	}
	if out.Len() == 0 {
		return "list_steps: no keywords found", true
	}
	return strings.TrimRight(out.String(), "\n"), false
}

func (s *Server) validate() (string, bool) {
	cfg, err := config.Load(s.ConfigPath)
	if err != nil {
		return "validate: " + err.Error(), true
	}
	results, err := lint.RunPathsWithConfig(s.ScenariosDir, s.StepsDir, cfg)
	if err != nil {
		return "validate: " + err.Error(), true
	}
	return results.Text(), results.Errors > 0
}

func (s *Server) startRun(mode string, arguments json.RawMessage) (string, bool) {
	var params struct {
		Filter string `json:"filter"`
		Procs  int    `json:"procs"`
	}
	if len(arguments) > 0 {
		if err := json.Unmarshal(arguments, &params); err != nil {
			return mode + " run: " + err.Error(), true
		}
	}
	if s.Runner == nil || s.Store == nil {
		return mode + " run: no runner configured (set --binary and --store)", true
	}
	if params.Procs < 0 {
		return mode + " run: procs must be non-negative", true
	}
	if params.Procs > 1 {
		return mode + " run: parallel procs need a repository checkout; trigger through serve --repo or --projects", true
	}
	ctx := context.Background()
	id, err := newRunID()
	if err != nil {
		return mode + " run: " + err.Error(), true
	}
	now := time.Now().UTC()
	run := store.Run{ID: id, Status: "queued", CreatedAt: now, UpdatedAt: now}
	if err := s.Store.Put(ctx, run); err != nil {
		return mode + " run: " + err.Error(), true
	}
	request := serve.RunRequest{Mode: mode, Filter: params.Filter, Procs: params.Procs}
	if err := s.Runner.Start(ctx, run, request); err != nil {
		return mode + " run: " + err.Error(), true
	}
	stored, err := s.Store.Get(ctx, id)
	if err != nil {
		return mode + " run: " + err.Error(), true
	}
	summary := fmt.Sprintf("runId: %s\nstatus: %s", id, stored.Status)
	return summary, stored.Status == "error"
}

func (s *Server) getReport(arguments json.RawMessage) (string, bool) {
	var params struct {
		RunID  string `json:"runId"`
		Format string `json:"format"`
	}
	if len(arguments) > 0 {
		if err := json.Unmarshal(arguments, &params); err != nil {
			return "get_report: " + err.Error(), true
		}
	}
	format := params.Format
	if format == "" {
		format = "markdown"
	}
	if !report.HasFormat(format) {
		return "get_report: unsupported format " + format, true
	}
	if s.Store == nil {
		return "get_report: no store configured (set --store)", true
	}
	ctx := context.Background()
	if params.RunID == "" {
		runs, err := s.Store.List(ctx)
		if err != nil {
			return "get_report: " + err.Error(), true
		}
		if len(runs) == 0 {
			return "get_report: no runs found", true
		}
		params.RunID = runs[len(runs)-1].ID // List returns oldest first.
	}
	raw, err := s.Store.GetArtifact(ctx, params.RunID, "ginkgo.json")
	if err != nil {
		return "get_report: " + err.Error(), true
	}
	stream, err := s.Store.GetArtifact(ctx, params.RunID, "events.jsonl")
	var records []events.Record
	if err == nil {
		// Events are optional: a partial stream still renders the spec report.
		records, _ = events.Parse(stream)
	} else if !errors.Is(err, store.ErrNotFound) {
		return "get_report: " + err.Error(), true
	}
	result, err := report.Normalize(params.RunID, raw, records)
	if err != nil {
		return "get_report: " + err.Error(), true
	}
	var templates report.Templates
	if rawTemplates, err := s.Store.GetArtifact(ctx, params.RunID, report.TemplatesArtifact); err == nil {
		templates, err = report.ParseTemplates(rawTemplates)
		if err != nil {
			return "get_report: " + err.Error(), true
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		return "get_report: " + err.Error(), true
	}
	data, err := report.RenderWith(format, result, templates)
	if err != nil {
		return err.Error(), true
	}
	return string(data), false
}

func (s *Server) getFlakes(arguments json.RawMessage) (string, bool) {
	var params struct {
		Window  int      `json:"window"`
		MinRuns int      `json:"minRuns"`
		Labels  []string `json:"labels"`
	}
	if len(arguments) > 0 {
		if err := json.Unmarshal(arguments, &params); err != nil {
			return "get_flakes: " + err.Error(), true
		}
	}
	window, minRuns := params.Window, params.MinRuns
	if window == 0 {
		window = 20
	}
	if minRuns == 0 {
		minRuns = 3
	}
	if window < 1 || window > 1000 || minRuns < 2 {
		return "get_flakes: window must be 1..1000 and minRuns at least 2", true
	}
	if s.Store == nil {
		return "get_flakes: no store configured (set --store)", true
	}
	filters := make([]struct{ namespace, value string }, 0, len(params.Labels))
	for _, constraint := range params.Labels {
		parts := strings.SplitN(constraint, ":", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return "get_flakes: invalid label " + constraint + " (want namespace:value)", true
		}
		filters = append(filters, struct{ namespace, value string }{parts[0], parts[1]})
	}
	ctx := context.Background()
	runs, err := s.Store.List(ctx)
	if err != nil {
		return "get_flakes: " + err.Error(), true
	}
	filtered := []store.Run{}
	for _, run := range runs {
		match := true
		for _, filter := range filters {
			found := false
			for _, value := range run.Labels[filter.namespace] {
				found = found || value == filter.value
			}
			if !found {
				match = false
				break
			}
		}
		if match {
			filtered = append(filtered, run)
		}
	}
	terminal := []store.Run{}
	for _, run := range filtered {
		switch run.Status {
		case "passed", "failed", "error", "timed_out", "cancelled":
			terminal = append(terminal, run)
		}
	}
	if len(terminal) > window {
		terminal = terminal[len(terminal)-window:]
	}
	points := make([]trend.Point, 0, len(terminal))
	for _, run := range terminal {
		point := trend.Point{RunID: run.ID, Status: run.Status, StartedAt: run.CreatedAt}
		raw, err := s.Store.GetArtifact(ctx, run.ID, "ginkgo.json")
		if err == nil {
			if result, err := report.Normalize(run.ID, raw, nil); err == nil {
				for _, spec := range result.Specs {
					point.Specs = append(point.Specs, trend.Spec{Name: spec.Name, State: spec.State})
				}
			}
		}
		points = append(points, point)
	}
	flakes := trend.Flakes(points, minRuns)
	if len(flakes) == 0 {
		return "no flaky scenarios found", false
	}
	var out strings.Builder
	fmt.Fprintf(&out, "flaky scenarios (last %d runs):\n", window)
	for _, flake := range flakes {
		fmt.Fprintf(&out, "- %s  %d runs: %d passed, %d failed  (%s)\n",
			flake.Name, flake.Runs, flake.Passed, flake.Failed, strings.Join(flake.States, ", "))
	}
	return strings.TrimRight(out.String(), "\n"), false
}

func newRunID() (string, error) {
	var suffix [4]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", err
	}
	return "run_" + time.Now().UTC().Format("20060102_150405") + "_" + hex.EncodeToString(suffix[:]), nil
}
