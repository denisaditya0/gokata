package workspace

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestToolBuildsAndCaches(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not available")
	}
	w, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	checkout := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(checkout, name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/tool\n\ngo 1.21\n")
	write("main.go", "package main\n\nfunc main() {}\n")

	sha := strings.Repeat("a", 40)
	ctx := context.Background()
	first, err := w.Tool(ctx, "https://host/suite", checkout, sha, ".")
	if err != nil {
		t.Fatalf("Tool: %v", err)
	}
	if info, err := os.Stat(first); err != nil || info.IsDir() {
		t.Fatalf("tool binary = %q, %v", first, err)
	}
	second, err := w.Tool(ctx, "https://host/suite", checkout, sha, ".")
	if err != nil || second != first {
		t.Errorf("second Tool = %q, %v; want cached %q", second, err, first)
	}
	if _, err := w.Tool(ctx, "https://host/suite", checkout, sha, ""); err == nil {
		t.Error("empty package must be rejected")
	}
}
