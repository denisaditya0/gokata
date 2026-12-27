package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEveryConfigFieldIsDocumented(t *testing.T) {
	missing := []string{}
	for _, path := range DocFieldPaths() {
		if d, ok := fieldDocs[path]; !ok || d.description == "" {
			missing = append(missing, path)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("config/doc field paths missing documentation: %v", missing)
	}
}

func TestDocumentedDefaultsMatchConfigDefaults(t *testing.T) {
	want := `"` + defaults().Timeout + `"`
	if defaultStrings["timeout"] != want {
		t.Fatalf("docs timeout default = %q, want %q", defaultStrings["timeout"], want)
	}
}

func TestRenderPagesCoverConfigModel(t *testing.T) {
	pages, err := RenderPages()
	if err != nil {
		t.Fatalf("RenderPages: %v", err)
	}
	quick := pages["quick-reference.md"]
	complete := pages["complete-reference.md"]
	index := pages["README.md"]
	for _, path := range DocFieldPaths() {
		if !strings.Contains(quick, "`"+path+"`") {
			t.Errorf("quick-reference.md missing %q", path)
		}
		if !strings.Contains(complete, "`"+path+"`") {
			t.Errorf("complete-reference.md missing %q", path)
		}
	}
	if !strings.Contains(index, "quick-reference.md") || !strings.Contains(index, "complete-reference.md") {
		t.Errorf("index page does not link to generated pages")
	}
}

func TestAnnotatedExampleLoads(t *testing.T) {
	if _, err := Load(filepath.Join("..", "examples", "config-example.yml")); err != nil {
		t.Fatalf("examples/config-example.yml: %v", err)
	}
}

func TestWritePagesAndCheckPages(t *testing.T) {
	dir := t.TempDir()
	written, err := WritePages(dir)
	if err != nil {
		t.Fatalf("WritePages: %v", err)
	}
	if len(written) != 3 {
		t.Fatalf("wrote %d pages, want 3", len(written))
	}
	stale, err := CheckPages(dir)
	if err != nil {
		t.Fatalf("CheckPages: %v", err)
	}
	if len(stale) != 0 {
		t.Fatalf("fresh pages reported stale: %v", stale)
	}
	// Change one file and confirm it is reported stale.
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("stale"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	stale, err = CheckPages(dir)
	if err != nil {
		t.Fatalf("CheckPages: %v", err)
	}
	if len(stale) != 1 || stale[0] != "README.md" {
		t.Fatalf("stale = %v, want [README.md]", stale)
	}
}
