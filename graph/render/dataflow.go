package render

import (
	"fmt"
	"strings"

	"github.com/denisaditya0/gokata/graph"
)

// DataflowMermaid renders context keys as nodes between their writers and
// readers. A key with no incoming reader edge is the K003 gap.
func DataflowMermaid(d graph.Dataflow) string {
	var b strings.Builder
	b.WriteString("flowchart LR\n")
	if len(d.Keys) == 0 {
		b.WriteString("\n  %% no captured context keys\n")
		return b.String()
	}

	b.WriteString("\n  %% context keys\n")
	for _, k := range d.Keys {
		fmt.Fprintf(&b, "  %s[(%s)]\n", k.ID, mindmapText(k.Key))
	}

	b.WriteString("\n  %% steps\n")
	seen := map[string]bool{}
	for _, k := range d.Keys {
		for _, u := range append(append([]graph.Use(nil), k.Producers...), k.Consumers...) {
			if seen[u.ID] {
				continue
			}
			seen[u.ID] = true
			fmt.Fprintf(&b, "  %s[\"%s\"]\n", u.ID, mindmapText(u.Label))
		}
	}

	b.WriteString("\n  %% writes\n")
	seenEdge := map[string]bool{}
	for _, k := range d.Keys {
		for _, u := range k.Producers {
			edge := u.ID + "->" + k.ID
			if seenEdge[edge] {
				continue
			}
			seenEdge[edge] = true
			fmt.Fprintf(&b, "  %s --> %s\n", u.ID, k.ID)
		}
	}

	b.WriteString("\n  %% reads\n")
	for _, k := range d.Keys {
		for _, u := range k.Consumers {
			edge := k.ID + "->" + u.ID
			if seenEdge[edge] {
				continue
			}
			seenEdge[edge] = true
			fmt.Fprintf(&b, "  %s --> %s\n", k.ID, u.ID)
		}
	}
	return b.String()
}
