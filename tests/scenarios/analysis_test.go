package features_test

// Dataflow and coverage artifacts. Both are projections of the captured suite
// model: the first shows context keys between their writers and readers, the
// second mirrors lint K002/K003 as a matrix.
//
// Enable with GOKATA_MODE=scan and GOKATA_EMIT=dataflow,coverage, e.g.:
//   GOKATA_MODE=scan GOKATA_EMIT=dataflow,coverage,events \
//     GOKATA_EVENTS_FILE=events.jsonl go test ./tests/scenarios -run TestFeatures
//
// Output paths: DATAFLOW_OUT (default: dataflow.mmd) and COVERAGE_OUT (default: coverage.md).

import (
	"fmt"
	"os"

	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/graph"
	"github.com/denisaditya0/gokata/graph/render"
	"github.com/denisaditya0/gokata/state"
	"github.com/denisaditya0/gokata/suite"
	. "github.com/onsi/ginkgo/v2"
)

var (
	dataflowMode = state.HasEmit(state.EmitDataflow)
	coverageMode = state.HasEmit(state.EmitCoverage)
)

var _ = ReportAfterSuite("dataflow view", func(_ Report) {
	if !dataflowMode {
		return
	}
	records, _ := events.ReadFile(events.Path())
	d := graph.BuildDataflow(suite.Capture(suite.Scenarios(), records))

	path := envOr("DATAFLOW_OUT", "dataflow.mmd")
	if err := os.WriteFile(path, []byte(render.DataflowMermaid(d)), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "dataflow: failed to write %s: %v\n", path, err)
		return
	}
	fmt.Printf("\n🔀 Dataflow written to %s (%d keys)\n", path, len(d.Keys))
})

var _ = ReportAfterSuite("coverage matrix", func(_ Report) {
	if !coverageMode {
		return
	}
	records, _ := events.ReadFile(events.Path())
	c := graph.BuildCoverage(suite.Capture(suite.Scenarios(), records))

	path := envOr("COVERAGE_OUT", "coverage.md")
	if err := os.WriteFile(path, []byte(render.CoverageMarkdown(c)), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "coverage: failed to write %s: %v\n", path, err)
		return
	}
	fmt.Printf("\n📊 Coverage written to %s (%d unused keywords, %d unconsumed keys)\n",
		path, c.UnusedKeywords, c.UnconsumedKeys)
})
