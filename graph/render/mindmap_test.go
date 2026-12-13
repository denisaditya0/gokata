package render

import (
	"strings"
	"testing"

	"github.com/denisaditya0/gokata/graph"
	"github.com/denisaditya0/gokata/suite"
)

func mindmapFixture() graph.Mindmap {
	return graph.BuildMindmap(suite.Model{
		SuiteVersion: suite.ModelVersion,
		Keywords: []suite.Keyword{{
			Service: "auth", Endpoint: "login", Source: "login.go:19",
			Branches: []suite.Branch{{
				Condition: "success",
				Asserts:   []suite.Assert{{Kind: "status", Desc: "status is 200"}},
				Produces:  []string{"token"},
				Fixtures:  []string{"username"},
			}},
		}},
	})
}

func TestMindmapMermaidShape(t *testing.T) {
	got := MindmapMermaid(mindmapFixture())
	for _, want := range []string{
		"mindmap\n",
		"  root((Suite))",
		"    auth",
		"      login",
		"        success",
		"          assert: status is 200",
		"          sets: token",
		"          fixture: username",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("mermaid mindmap missing %q:\n%s", want, got)
		}
	}
}

func TestMindmapMarkmapShape(t *testing.T) {
	got := MindmapMarkmap(mindmapFixture())
	for _, want := range []string{
		"# Suite\n",
		"## auth",
		"### login",
		"- source: login.go:19",
		"#### success",
		"- assert: status is 200",
		"- sets: token",
		"- fixture: username",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("markmap missing %q:\n%s", want, got)
		}
	}
}

func TestMindmapRenderersEscapeNames(t *testing.T) {
	mm := graph.BuildMindmap(suite.Model{Keywords: []suite.Keyword{{
		Service: "auth (svc)", Endpoint: "login\ntwo",
		Branches: []suite.Branch{{Condition: "success", Asserts: []suite.Assert{{Kind: "field", Path: "a#b"}}}},
	}}})

	mermaid := MindmapMermaid(mm)
	if strings.Contains(mermaid, "svc)") || strings.Contains(mermaid, "login\ntwo") {
		t.Errorf("mermaid names not escaped:\n%s", mermaid)
	}
	if !strings.Contains(mermaid, "auth [svc]") {
		t.Errorf("parentheses should become brackets:\n%s", mermaid)
	}

	markmap := MindmapMarkmap(mm)
	if strings.Contains(markmap, "login\ntwo") {
		t.Errorf("markmap heading not escaped:\n%s", markmap)
	}
	if !strings.Contains(markmap, "- assert: field a#b") {
		t.Errorf("path with # should stay intact in a bullet:\n%s", markmap)
	}
}
