package scenarios

import (
	"flag"
	"fmt"
	"os"
	"testing"
)

var (
	reportPath = flag.String("ginkgo.json-report", "", "report output path")
	_          = flag.String("ginkgo.label-filter", "", "ignored by this fixture")
)

// TestMain writes a minimal Ginkgo-shaped report and event so the runner can
// exercise checkout, build, spawn and artifact collection without a network.
func TestMain(m *testing.M) {
	flag.Parse()
	if *reportPath != "" {
		report := `{"suiteDescription":"container fixture","suiteSucceeded":true,` +
			`"specReports":[{"leafNodeText":"smoke","state":"passed"}]}`
		if err := os.WriteFile(*reportPath, []byte(report), 0644); err != nil {
			fmt.Fprintln(os.Stderr, "fixture: report:", err)
			os.Exit(1)
		}
	}
	if path := os.Getenv("GOKATA_EVENTS_FILE"); path != "" {
		event := `{"type":"scenario_end","timestamp":"2026-12-15T00:00:00Z",` +
			`"data":{"name":"smoke","status":"passed"}}` + "\n"
		// Append: the runner wrote suite_start before this process started.
		file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if err != nil {
			fmt.Fprintln(os.Stderr, "fixture: events:", err)
			os.Exit(1)
		}
		if _, err := file.WriteString(event); err != nil {
			fmt.Fprintln(os.Stderr, "fixture: events:", err)
			os.Exit(1)
		}
		if err := file.Close(); err != nil {
			fmt.Fprintln(os.Stderr, "fixture: events:", err)
			os.Exit(1)
		}
	}
	os.Exit(m.Run())
}

func TestSmoke(t *testing.T) {}
