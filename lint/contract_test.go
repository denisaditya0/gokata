package lint

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// runtimeCodes are documented in DESIGN §4.3 but enforced outside the linter.
var runtimeCodes = map[string]string{
	"E007": "enforced at validate time by secrets (missing ${VAR})",
}

var (
	codeRow        = regexp.MustCompile("^\\| `([KEW]\\d{3})`")
	codeLiteral    = regexp.MustCompile(`Code:\s+"([KEW]\d{3})"`)
	implementedSrc = []string{".", filepath.Join("..", "astx")}
)

// TestDocumentedCodesAreImplemented keeps DESIGN §4.3 honest: a code in the
// table must be emitted by the linter or the AST scan, and every emitted code
// must be documented. The K004/K005 drift is why this exists.
func TestDocumentedCodesAreImplemented(t *testing.T) {
	documented := map[string]bool{}
	raw, err := os.ReadFile(filepath.Join("..", "DESIGN.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if m := codeRow.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			documented[m[1]] = true
		}
	}
	if len(documented) == 0 {
		t.Fatal("no lint codes parsed from DESIGN.md")
	}

	implemented := map[string]bool{}
	for _, dir := range implementedSrc {
		paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range paths {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range codeLiteral.FindAllStringSubmatch(string(src), -1) {
				implemented[m[1]] = true
			}
		}
	}
	if len(implemented) == 0 {
		t.Fatal("no code literals found in the linter or the AST scan")
	}

	var missing []string
	for code := range documented {
		if !implemented[code] && runtimeCodes[code] == "" {
			missing = append(missing, code)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("documented in DESIGN §4.3 but not implemented: %v", missing)
	}

	var undocumented []string
	for code := range implemented {
		if !documented[code] {
			undocumented = append(undocumented, code)
		}
	}
	sort.Strings(undocumented)
	if len(undocumented) > 0 {
		t.Errorf("implemented but missing from DESIGN §4.3: %v", undocumented)
	}
}
