package features_test

// Mindmap artifact: the keyword tree (service → endpoint → condition → detail)
// projected from the captured suite model. Both targets are pure renders of
// that one tree.
//
// Enable with GOKATA_MODE=scan and GOKATA_EMIT=mindmap, e.g.:
//   GOKATA_MODE=scan GOKATA_EMIT=mindmap,events GOKATA_EVENTS_FILE=events.jsonl go test ./tests/scenarios -run TestFeatures
//
// Output paths: MINDMAP_OUT (default: mindmap.mmd) and MARKMAP_OUT (default: mindmap.md).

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

var mindmapMode = state.HasEmit(state.EmitMindmap)

var _ = ReportAfterSuite("mindmap renderer", func(_ Report) {
	if !mindmapMode {
		return
	}

	records, _ := events.ReadFile(events.Path())
	mm := graph.BuildMindmap(suite.Capture(suite.Scenarios(), records))

	mmdPath := envOr("MINDMAP_OUT", "mindmap.mmd")
	if err := os.WriteFile(mmdPath, []byte(render.MindmapMermaid(mm)), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "mindmap: failed to write %s: %v\n", mmdPath, err)
		return
	}

	mdPath := envOr("MARKMAP_OUT", "mindmap.md")
	if err := os.WriteFile(mdPath, []byte(render.MindmapMarkmap(mm)), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "markmap: failed to write %s: %v\n", mdPath, err)
		return
	}

	fmt.Printf("\n🧠 Mindmap written to %s and %s (%d services)\n",
		mmdPath, mdPath, len(mm.Services))
})
