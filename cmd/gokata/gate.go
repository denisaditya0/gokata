package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/gate"
	"github.com/denisaditya0/gokata/report"
	"github.com/denisaditya0/gokata/store"
)

// runGate applies a quality policy to a stored run. Exit 3 means the policy
// failed, so CI distinguishes it from a failed suite (1).
func runGate(args []string) int {
	fs := flag.NewFlagSet("gate", flag.ContinueOnError)
	id := fs.String("id", "", "run id (default: most recent)")
	storeDir := fs.String("store", "reports", "run store directory")
	configPath := fs.String("config", "", "config file (default: search upward)")
	minPassRate := fs.Float64("min-pass-rate", 0, "minimum spec pass rate 0..1 (0 = off)")
	maxFailures := fs.Int("max-failures", -1, "maximum failed specs (-1 = off)")
	maxFlakes := fs.Int("max-flakes", -1, "maximum flaky specs (-1 = off)")
	requirePass := fs.Bool("require-pass", true, "require the run itself to have passed")
	asJSON := fs.Bool("json", false, "print the verdict as JSON")
	if err := parseArgs(fs, args); err != nil {
		return 2
	}
	if fs.NArg() > 1 || (*id != "" && fs.NArg() > 0) {
		fmt.Fprintln(os.Stderr, "gate: give at most one run id (positional or --id)")
		return 2
	}
	if fs.NArg() == 1 {
		*id = fs.Arg(0)
	}
	if *minPassRate < 0 || *minPassRate > 1 {
		fmt.Fprintln(os.Stderr, "gate: --min-pass-rate must be between 0 and 1")
		return 2
	}
	if *maxFailures < -1 || *maxFlakes < -1 {
		fmt.Fprintln(os.Stderr, "gate: --max-failures and --max-flakes must be -1 or non-negative")
		return 2
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gate: config: %v\n", err)
		return 1
	}
	st, err := store.FromConfig(cfg.Plugins, *storeDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gate: store: %v\n", err)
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
			fmt.Fprintln(os.Stderr, "gate: no runs found; pass a run id")
			return 1
		}
		runID = runs[len(runs)-1].ID
	}
	stored, err := st.Get(ctx, runID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gate: %v\n", err)
		return 1
	}
	raw, err := st.GetArtifact(ctx, runID, "ginkgo.json")
	if err != nil {
		fmt.Fprintf(os.Stderr, "gate: run %s has no ginkgo.json report: %v\n", runID, err)
		return 1
	}
	var stream []events.Record
	if data, err := st.GetArtifact(ctx, runID, "events.jsonl"); err == nil {
		stream, _ = events.Parse(data)
	}
	result, err := report.Normalize(runID, raw, stream)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gate: report: %v\n", err)
		return 1
	}
	result.Status = stored.Status
	result.Filter = stored.Filter

	verdict := gate.Evaluate(result, gate.Policy{
		MinPassRate: *minPassRate,
		MaxFailures: *maxFailures,
		MaxFlakes:   *maxFlakes,
		RequirePass: *requirePass,
	})
	if *asJSON {
		data, err := json.MarshalIndent(verdict, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "gate: %v\n", err)
			return 1
		}
		fmt.Println(string(data))
	} else {
		printVerdict(verdict)
	}
	if !verdict.OK() {
		return 3
	}
	return 0
}

func printVerdict(verdict gate.Verdict) {
	s := verdict.Summary
	filter := ""
	if s.Filter != "" {
		filter = " filter=" + s.Filter
	}
	fmt.Printf("run %s status=%s%s specs=%d passed=%d failed=%d skipped=%d pass-rate=%.3f flakes=%d\n",
		s.RunID, s.Status, filter, s.Passed+s.Failed+s.Skipped, s.Passed, s.Failed, s.Skipped, s.PassRate, s.Flakes)
	for _, violation := range verdict.Violations {
		fmt.Printf("  violation: %s\n", violation)
	}
	if verdict.OK() {
		fmt.Println("gate: passed")
		return
	}
	fmt.Println("gate: failed")
}
