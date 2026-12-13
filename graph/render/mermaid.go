package render

import (
	"fmt"
	"strings"

	"github.com/denisaditya0/gokata/graph"
)

// JourneyMermaid renders the journey graph as a mermaid flowchart: flat, no
// grouping, each scenario a labelled walk from its entry node.
func JourneyMermaid(j graph.Journey) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%%%% Journey map: %d scenarios (no execution)\n", len(j.Scenarios))
	b.WriteString("flowchart TD\n")

	// Step nodes, each defined once even when several scenarios walk it.
	b.WriteString("\n  %% step nodes (shared)\n")
	for _, n := range j.Nodes {
		fmt.Fprintf(&b, "  %s[\"%s\"]\n", n.ID, escape(n.Label))
	}

	// Scenario entry nodes carry the collected labels.
	b.WriteString("\n  %% scenario entry points (labels collected)\n")
	for _, sc := range j.Scenarios {
		if len(sc.Steps) == 0 {
			continue
		}
		display := escape(sc.Name)
		if len(sc.Labels) > 0 {
			display += " <br/> " + escape(strings.Join(sc.Labels, " "))
		}
		fmt.Fprintf(&b, "  %s([\"%s\"])\n", sc.ID, display)
	}

	// One labelled edge per scenario, then plain step-to-step hops.
	b.WriteString("\n  %% scenario flows\n")
	for _, sc := range j.Scenarios {
		if len(sc.Steps) == 0 {
			continue
		}
		from := sc.ID
		for i, st := range sc.Steps {
			if i == 0 {
				fmt.Fprintf(&b, "  %s -->|%s| %s\n", from, escape(sc.Name), st.Node)
			} else {
				fmt.Fprintf(&b, "  %s --> %s\n", from, st.Node)
			}
			from = st.Node
		}
	}

	writeBucket(&b, "project", j.Projects)
	writeBucket(&b, "service", j.Services)
	writeBucket(&b, "env", j.Envs)

	return b.String()
}

func writeBucket(b *strings.Builder, name string, vals []string) {
	if len(vals) == 0 {
		return
	}
	fmt.Fprintf(b, "\n  %%%% %s: %s\n", name, strings.Join(vals, ", "))
}

func escape(s string) string {
	return strings.NewReplacer(
		"\"", "'", "(", " ", ")", " ", "\n", " ", "\r", " ", "\\", "\\\\",
	).Replace(s)
}
