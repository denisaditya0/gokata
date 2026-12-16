package store

import (
	"os/exec"
	"strings"
	"testing"
)

// TestStoreHasNoThirdPartyDeps keeps the port importable without the SQLite
// driver or any other heavy implementation dependency.
func TestStoreHasNoThirdPartyDeps(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-f",
		`{{if not .Standard}}{{.ImportPath}}{{end}}`, ".").Output()
	if err != nil {
		t.Fatalf("go list -deps: %v", err)
	}
	for _, pkg := range strings.Fields(string(out)) {
		if pkg != "github.com/denisaditya0/gokata/store" {
			t.Errorf("store depends on non-stdlib package %s", pkg)
		}
	}
}
