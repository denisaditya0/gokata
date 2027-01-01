package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/report"
	"github.com/denisaditya0/gokata/serve"
	"github.com/denisaditya0/gokata/store"
)

// parseArgs moves positional arguments after flags so `gokata report <id>
// --format html` works; every flag here takes a value.
func parseArgs(fs *flag.FlagSet, args []string) error {
	var flags, rest []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if strings.HasPrefix(arg, "-") {
			flags = append(flags, arg)
			if !strings.Contains(arg, "=") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				flags = append(flags, args[i+1])
				i++
			}
			continue
		}
		rest = append(rest, arg)
	}
	return fs.Parse(append(flags, rest...))
}

// stageEnvMismatch warns when the filter selects a stage value other than the
// fixture environment. Ginkgo label filters are flat: terms are ANDed on
// commas, ORed on |, and ! negates. Only bare terms naming a stage value other
// than dataEnv warn.
func stageEnvMismatch(cfg *config.Config, filter, dataEnv string) string {
	if filter == "" || dataEnv == "" || cfg.RunContext == "" {
		return ""
	}
	rule, ok := cfg.Labels[cfg.RunContext]
	if !ok || len(rule.Enum) == 0 {
		return ""
	}
	stages := map[string]bool{}
	for _, v := range rule.Enum {
		stages[v] = true
	}
	for _, term := range filterTerms(filter) {
		if strings.HasPrefix(term, "!") {
			continue
		}
		if stages[term] && term != dataEnv {
			return fmt.Sprintf("filter selects %s=%q but DATA_ENV=%q; fixtures come from %q",
				cfg.RunContext, term, dataEnv, dataEnv)
		}
	}
	return ""
}

// filterTerms splits a Ginkgo label filter into terms (comma is AND, | is OR,
// ! negates and stays attached so callers can skip exclusions).
func filterTerms(filter string) []string {
	split := strings.FieldsFunc(filter, func(r rune) bool { return r == ',' || r == '|' })
	terms := make([]string, 0, len(split))
	for _, term := range split {
		if term = strings.TrimSpace(term); term != "" {
			terms = append(terms, term)
		}
	}
	return terms
}

// runRun executes one suite binary and records the run in the configured store.
func runRun(args []string) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	binary := fs.String("binary", "", "compiled suite binary (required)")
	mode := fs.String("mode", "real", "real | dry | scan")
	filter := fs.String("filter", "", "Ginkgo label filter")
	storeDir := fs.String("store", "reports", "run store directory")
	configPath := fs.String("config", "", "config file (default: search upward)")
	dataEnv := fs.String("data-env", "", "fixture environment passed to the suite (e.g. sit)")
	seed := fs.Int64("seed", 0, "Ginkgo random seed (0 = random)")
	flakeAttempts := fs.Int("flake-attempts", 0, "Ginkgo flake attempts per spec (0 = off)")
	runTimeout := fs.Duration("run-timeout", 0, "run deadline (0 disables)")
	if err := parseArgs(fs, args); err != nil {
		return 2
	}
	if *binary == "" || (*mode != "real" && *mode != "dry" && *mode != "scan") {
		fmt.Fprintln(os.Stderr, "run: --binary is required and --mode must be real, dry or scan")
		return 2
	}
	if *seed < 0 || *flakeAttempts < 0 || *runTimeout < 0 {
		fmt.Fprintln(os.Stderr, "run: --seed, --flake-attempts and --run-timeout must be non-negative")
		return 2
	}
	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "run: config: %v\n", err)
		return 1
	}
	if msg := stageEnvMismatch(cfg, *filter, *dataEnv); msg != "" {
		fmt.Fprintf(os.Stderr, "run: warning: %s\n", msg)
	}
	st, err := store.FromConfig(cfg.Plugins, *storeDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "run: store: %v\n", err)
		return 1
	}
	if closer, ok := st.(interface{ Close() error }); ok {
		defer closer.Close()
	}
	ctx := context.Background()
	id, err := newRunID()
	if err != nil {
		fmt.Fprintf(os.Stderr, "run: %v\n", err)
		return 1
	}
	now := time.Now().UTC()
	run := store.Run{ID: id, Seed: *seed, Filter: *filter, Status: "queued", CreatedAt: now, UpdatedAt: now}
	if err := st.Put(ctx, run); err != nil {
		fmt.Fprintf(os.Stderr, "run: %v\n", err)
		return 1
	}
	runner := &serve.LocalRunner{
		Binary: *binary, Store: st,
		RunTimeout: *runTimeout, KillGrace: 10 * time.Second,
		EventsOwner: cfg.Events.Owner, DataSource: cfg.Data.Source,
		DataEnv: *dataEnv, RunContext: cfg.RunContext,
	}
	if err := runner.Start(ctx, run, serve.RunRequest{
		Mode: *mode, Filter: *filter, Seed: *seed, FlakeAttempts: *flakeAttempts,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "run: %v\n", err)
		return 1
	}
	stored, err := st.Get(ctx, id)
	if err != nil {
		fmt.Fprintf(os.Stderr, "run: %v\n", err)
		return 1
	}
	fmt.Printf("runId: %s\nstatus: %s\n", id, stored.Status)
	if stored.Status == "failed" || stored.Status == "error" {
		return 1
	}
	return 0
}

// runReport renders a stored run without re-executing anything (D12).
func runReport(args []string) int {
	fs := flag.NewFlagSet("report", flag.ContinueOnError)
	id := fs.String("id", "", "run id (default: most recent)")
	format := fs.String("format", "json", "json | junit | markdown | html")
	out := fs.String("out", "", "write to file instead of stdout")
	storeDir := fs.String("store", "reports", "run store directory")
	configPath := fs.String("config", "", "config file (default: search upward)")
	if err := parseArgs(fs, args); err != nil {
		return 2
	}
	if fs.NArg() > 1 || (*id != "" && fs.NArg() > 0) {
		fmt.Fprintln(os.Stderr, "report: give at most one run id (positional or --id)")
		return 2
	}
	if fs.NArg() == 1 {
		*id = fs.Arg(0)
	}
	if !report.HasFormat(*format) {
		fmt.Fprintf(os.Stderr, "report: unknown format %q; want %v\n", *format, report.Formats())
		return 2
	}
	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "report: config: %v\n", err)
		return 1
	}
	templateRoot := "."
	if cfg.Path != "" {
		templateRoot = filepath.Dir(cfg.Path)
	}
	if err := report.ApplyTemplates(cfg.Plugins, templateRoot); err != nil {
		fmt.Fprintf(os.Stderr, "report: templates: %v\n", err)
		return 1
	}
	st, err := store.FromConfig(cfg.Plugins, *storeDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "report: store: %v\n", err)
		return 1
	}
	if closer, ok := st.(interface{ Close() error }); ok {
		defer closer.Close()
	}
	ctx := context.Background()
	runID := *id
	if runID == "" {
		runs, err := st.List(ctx)
		if err != nil || len(runs) == 0 {
			fmt.Fprintln(os.Stderr, "report: no runs found; pass a run id")
			return 1
		}
		runID = runs[len(runs)-1].ID
	}
	if _, err := st.Get(ctx, runID); err != nil {
		fmt.Fprintf(os.Stderr, "report: %v\n", err)
		return 1
	}
	raw, err := st.GetArtifact(ctx, runID, "ginkgo.json")
	if err != nil {
		fmt.Fprintf(os.Stderr, "report: %v\n", err)
		return 1
	}
	var stream []events.Record
	if data, err := st.GetArtifact(ctx, runID, "events.jsonl"); err == nil {
		stream, err = events.Parse(data)
		if err != nil {
			fmt.Fprintf(os.Stderr, "report: %v\n", err)
			return 1
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		fmt.Fprintf(os.Stderr, "report: %v\n", err)
		return 1
	}
	result, err := report.Normalize(runID, raw, stream)
	if err != nil {
		fmt.Fprintf(os.Stderr, "report: %v\n", err)
		return 1
	}
	var templates report.Templates
	if rawTemplates, err := st.GetArtifact(ctx, runID, report.TemplatesArtifact); err == nil {
		templates, err = report.ParseTemplates(rawTemplates)
		if err != nil {
			fmt.Fprintf(os.Stderr, "report: %v\n", err)
			return 1
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		fmt.Fprintf(os.Stderr, "report: %v\n", err)
		return 1
	}
	data, err := report.RenderWith(*format, result, templates)
	if err != nil {
		fmt.Fprintf(os.Stderr, "report: %v\n", err)
		return 1
	}
	if *out != "" {
		if err := os.WriteFile(*out, data, 0644); err != nil {
			fmt.Fprintf(os.Stderr, "report: %v\n", err)
			return 1
		}
		fmt.Printf("report: wrote %s\n", *out)
		return 0
	}
	fmt.Println(string(data))
	return 0
}

func newRunID() (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "run-" + hex.EncodeToString(raw[:]), nil
}
