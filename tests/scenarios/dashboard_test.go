package features_test

// Dashboard data contract. The scan writes the journey JSON straight into
// web/ so the dashboard never needs a manual copy step; CI regenerates it and
// fails when the committed sample is stale.
//
// Enable with GOKATA_MODE=scan and GOKATA_EMIT=graph,dashboard, e.g.:
//   GOKATA_MODE=scan GOKATA_EMIT=graph,dashboard GOKATA_EVENTS_FILE=events.jsonl \
//     go test ./tests/scenarios -run TestFeatures
//
// Output path: DASHBOARD_OUT (default: ../../web/journey.json, relative to the
// package directory).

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

var dashboardMode = state.HasEmit(state.EmitDashboard)

var _ = ReportAfterSuite("dashboard data", func(_ Report) {
	if !dashboardMode {
		return
	}

	records, _ := events.ReadFile(events.Path())
	journey := graph.BuildJourney(suite.Capture(suite.Scenarios(), records))
	data, err := render.JourneyJSON(journey)
	if err != nil {
		fmt.Fprintf(os.Stderr, "dashboard: failed to render json: %v\n", err)
		return
	}

	path := envOr("DASHBOARD_OUT", "../../web/journey.json")
	if err := os.WriteFile(path, data, 0644); err != nil {
		fmt.Fprintf(os.Stderr, "dashboard: failed to write %s: %v\n", path, err)
		return
	}

	fmt.Printf("\nDashboard data written to %s (%d scenarios)\n", path, len(journey.Scenarios))
})
