package render

import (
	"fmt"
	"strings"

	"github.com/denisaditya0/gokata/graph"
)

// CoverageMarkdown renders the K002/K008/K003 matrix: which keywords and
// conditions no scenario reaches, and which produced keys nobody reads.
func CoverageMarkdown(c graph.Coverage) string {
	var b strings.Builder
	b.WriteString("# Coverage\n")

	b.WriteString("\n## Keywords (K002)\n\n")
	b.WriteString("| Service | Endpoint | Referenced | Source |\n")
	b.WriteString("|---|---|---|---|\n")
	for _, k := range c.Keywords {
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n",
			cell(k.Service), cell(k.Endpoint), yesNo(k.Referenced), cell(k.Source))
	}

	b.WriteString("\n## Conditions (K008)\n\n")
	b.WriteString("| Service | Endpoint | Condition | Referenced | Scenarios |\n")
	b.WriteString("|---|---|---|---|---|\n")
	for _, cnd := range c.Conditions {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n",
			cell(cnd.Service), cell(cnd.Endpoint), cell(cnd.Condition),
			yesNo(cnd.Referenced), cell(strings.Join(cnd.Scenarios, ", ")))
	}

	b.WriteString("\n## Context keys (K003)\n\n")
	b.WriteString("| Key | Produced by | Read by | Covered |\n")
	b.WriteString("|---|---|---|---|\n")
	for _, k := range c.Keys {
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n",
			cell(k.Key), cell(strings.Join(k.Producers, ", ")),
			cell(strings.Join(k.Consumers, ", ")), yesNo(k.Covered))
	}

	fmt.Fprintf(&b, "\nUnused keywords: %d · unreferenced conditions: %d · unconsumed keys: %d\n",
		c.UnusedKeywords, c.UnreferencedConditions, c.UnconsumedKeys)
	return b.String()
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

func cell(s string) string {
	return strings.NewReplacer("|", "\\|", "\n", " ", "\r", " ").Replace(s)
}
