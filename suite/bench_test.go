package suite

import (
	"fmt"
	"strings"
	"testing"
)

func benchScenarioYAML() []byte {
	var b strings.Builder
	b.WriteString("scenarios:\n")
	for i := 0; i < 50; i++ {
		fmt.Fprintf(&b, "  - scenario: Scenario %d\n    service: auth\n    labels:\n      stage: [sit]\n    steps:\n      - {endpoint: login, service: auth, condition: success}\n      - {endpoint: logout, service: auth, condition: success}\n", i)
	}
	return []byte(b.String())
}

func BenchmarkParseScenarioData(b *testing.B) {
	raw := benchScenarioYAML()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ParseScenarioData(raw); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkBuildModelRedactedJSON(b *testing.B) {
	scenarios, err := ParseScenarioData(benchScenarioYAML())
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		model := BuildModel(scenarios)
		if _, err := model.RedactedJSON(); err != nil {
			b.Fatal(err)
		}
	}
}
