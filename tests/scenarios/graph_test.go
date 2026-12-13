package features_test

// Journey-map artifact. Scenario registration is data (suite.Scenario), so the
// flow graph is a pure projection: scan captures the dataflow, graph builds the
// nodes/edges, render writes the files. Nothing is parsed out of display names.
//
// Enable with GOKATA_MODE=scan and GOKATA_EMIT=graph, e.g.:
//   GOKATA_MODE=scan GOKATA_EMIT=graph,events GOKATA_EVENTS_FILE=events.jsonl go test ./tests/scenarios -run TestFeatures
//
// Note: use `go test` (not `ginkgo run --dry-run`). Ginkgo's own --dry-run
// skips It bodies, so the validators never run and nothing gets captured.
//
// Output paths: GRAPH_OUT (default: journey.mmd) and GRAPH_JSON (default: journey.json).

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

var graphMode = state.HasEmit(state.EmitGraph)

var _ = ReportAfterSuite("journey scanner", func(_ Report) {
	if !graphMode {
		return
	}

	records, _ := events.ReadFile(events.Path())
	journey := graph.BuildJourney(suite.Capture(suite.Scenarios(), records))

	mmdPath := envOr("GRAPH_OUT", "journey.mmd")
	if err := os.WriteFile(mmdPath, []byte(render.JourneyMermaid(journey)), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "graph: failed to write %s: %v\n", mmdPath, err)
		return
	}

	jsonPath := envOr("GRAPH_JSON", "journey.json")
	data, err := render.JourneyJSON(journey)
	if err != nil {
		fmt.Fprintf(os.Stderr, "graph: failed to render json: %v\n", err)
		return
	}
	if err := os.WriteFile(jsonPath, data, 0644); err != nil {
		fmt.Fprintf(os.Stderr, "graph: failed to write %s: %v\n", jsonPath, err)
		return
	}

	fmt.Printf("\n🗺  Journey map written to %s and %s (%d scenarios)\n",
		mmdPath, jsonPath, len(journey.Scenarios))
})

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
