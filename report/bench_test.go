package report

import (
	"fmt"
	"testing"
)

func benchResult() RunResult {
	specs := make([]Spec, 100)
	for i := range specs {
		specs[i] = Spec{
			Name: fmt.Sprintf("scenario %d", i), State: "failed",
			Message: "status 500 supersecretvalue at /home/runner/work/gokata/steps.go",
		}
	}
	return RunResult{RunID: "run-1", Suite: "suite", Status: "failed", Specs: specs}
}

func BenchmarkRenderJSON(b *testing.B)     { benchRender(b, "json") }
func BenchmarkRenderJUnit(b *testing.B)    { benchRender(b, "junit") }
func BenchmarkRenderMarkdown(b *testing.B) { benchRender(b, "markdown") }
func BenchmarkRenderHTML(b *testing.B)     { benchRender(b, "html") }

func benchRender(b *testing.B, format string) {
	b.Setenv("GOKATA_BENCH_TOKEN", "supersecretvalue")
	result := benchResult()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Render(format, result); err != nil {
			b.Fatal(err)
		}
	}
}
