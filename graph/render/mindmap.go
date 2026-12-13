package render

import (
	"fmt"
	"strings"

	"github.com/denisaditya0/gokata/graph"
	"github.com/denisaditya0/gokata/suite"
)

// MindmapMermaid renders the mindmap tree as a mermaid `mindmap` diagram:
// root → service → endpoint → condition → detail.
func MindmapMermaid(mm graph.Mindmap) string {
	var b strings.Builder
	b.WriteString("mindmap\n")
	fmt.Fprintf(&b, "  root((%s))\n", mindmapText(mm.Name))
	for _, s := range mm.Services {
		fmt.Fprintf(&b, "    %s\n", mindmapText(s.Name))
		for _, e := range s.Endpoints {
			fmt.Fprintf(&b, "      %s\n", mindmapText(e.Name))
			for _, c := range e.Conditions {
				fmt.Fprintf(&b, "        %s\n", mindmapText(c.Name))
				for _, a := range c.Asserts {
					fmt.Fprintf(&b, "          %s\n", mindmapText(assertLabel(a)))
				}
				for _, v := range c.Requires {
					fmt.Fprintf(&b, "          uses: %s\n", mindmapText(v))
				}
				for _, v := range c.Produces {
					fmt.Fprintf(&b, "          sets: %s\n", mindmapText(v))
				}
				for _, v := range c.Fixtures {
					fmt.Fprintf(&b, "          fixture: %s\n", mindmapText(v))
				}
			}
		}
	}
	return b.String()
}

// MindmapMarkmap renders the same tree as markdown for markmap. Headings are
// the hierarchy; the detail lines are leaves.
func MindmapMarkmap(mm graph.Mindmap) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", markdownText(mm.Name))
	for _, s := range mm.Services {
		markmapHeading(&b, 2, s.Name)
		for _, e := range s.Endpoints {
			markmapHeading(&b, 3, e.Name)
			if e.Source != "" {
				fmt.Fprintf(&b, "- source: %s\n", markdownText(e.Source))
			}
			for _, c := range e.Conditions {
				markmapHeading(&b, 4, c.Name)
				for _, a := range c.Asserts {
					fmt.Fprintf(&b, "- %s\n", markdownText(assertLabel(a)))
				}
				for _, v := range c.Requires {
					fmt.Fprintf(&b, "- uses: %s\n", markdownText(v))
				}
				for _, v := range c.Produces {
					fmt.Fprintf(&b, "- sets: %s\n", markdownText(v))
				}
				for _, v := range c.Fixtures {
					fmt.Fprintf(&b, "- fixture: %s\n", markdownText(v))
				}
			}
		}
	}
	return b.String()
}

func markmapHeading(b *strings.Builder, level int, text string) {
	fmt.Fprintf(b, "\n%s %s\n", strings.Repeat("#", level), markdownText(text))
}

// assertLabel prefers the captured intent; the fallback keeps astx asserts,
// which have no desc, readable.
func assertLabel(a suite.Assert) string {
	if a.Desc != "" {
		return "assert: " + a.Desc
	}
	if a.Path != "" {
		return "assert: " + a.Kind + " " + a.Path
	}
	return "assert: " + a.Kind
}

// mindmapText removes characters that mermaid would read as shape syntax.
func mindmapText(s string) string {
	return strings.NewReplacer(
		"\n", " ", "\r", " ", "\\", "/", "(", "[", ")", "]", "\"", "'",
	).Replace(s)
}

// markdownText keeps names on one heading line. A leading '#' would add an
// extra heading level, so only that one is neutralized.
func markdownText(s string) string {
	s = strings.NewReplacer("\n", " ", "\r", " ").Replace(s)
	if strings.HasPrefix(strings.TrimSpace(s), "#") {
		return " " + s
	}
	return s
}
