package features_test

// Suite-model capture. When GOKATA_EMIT=suite, the scan run writes the
// enriched model (keywords + dataflow + deps) next to the graph artifacts.
// Set SUITE_OUT to choose the path (default: suite.json).

import (
	"fmt"
	"os"

	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/state"
	"github.com/denisaditya0/gokata/suite"
	. "github.com/onsi/ginkgo/v2"
)

var _ = ReportAfterSuite("suite capture", func(_ Report) {
	if !state.HasEmit(state.EmitSuite) {
		return
	}

	path := os.Getenv("SUITE_OUT")
	if path == "" {
		path = "suite.json"
	}
	records, _ := events.ReadFile(events.Path())
	model := suite.Capture(suite.Scenarios(), records)

	data, err := model.RedactedJSON()
	if err != nil {
		fmt.Fprintf(os.Stderr, "suite: failed to render model: %v\n", err)
		return
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		fmt.Fprintf(os.Stderr, "suite: failed to write %s: %v\n", path, err)
		return
	}

	fmt.Printf("\n🧾 Suite model written to %s (%d keywords, %d scenarios)\n",
		path, len(model.Keywords), len(model.Scenarios))
})
