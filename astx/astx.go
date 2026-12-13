// Package astx extracts keyword details from Go source without executing it (D11).
package astx

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type Assert struct {
	Kind     string `json:"kind"`
	Path     string `json:"path,omitempty"`
	Expected any    `json:"expected,omitempty"`
	Line     int    `json:"line,omitempty"`
}

type Branch struct {
	Condition string   `json:"condition"`
	Requires  []string `json:"requires,omitempty"`
	Produces  []string `json:"produces,omitempty"`
	Fixtures  []string `json:"fixtures,omitempty"`
	Asserts   []Assert `json:"asserts,omitempty"`
}

type Keyword struct {
	Service    string   `json:"service"`
	Endpoint   string   `json:"endpoint"`
	Conditions []string `json:"conditions,omitempty"`
	Branches   []Branch `json:"branches,omitempty"`
	// Flat rollups: the union across branches and unconditional code.
	Requires []string `json:"requires,omitempty"`
	Produces []string `json:"produces,omitempty"`
	Fixtures []string `json:"fixtures,omitempty"`
	Asserts  []Assert `json:"asserts,omitempty"`
	Source   string   `json:"source"`
}

type Finding struct {
	Code    string `json:"code"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Message string `json:"message"`
}

type Scan struct {
	Keywords []Keyword `json:"keywords"`
	Findings []Finding `json:"findings,omitempty"`
}

// ScanDir walks root and extracts every Execute* method as a keyword.
// Service names come from the directory holding the file.
func ScanDir(root string) (*Scan, error) {
	scan := &Scan{}
	fset := token.NewFileSet()

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		return scanFile(scan, fset, path, filepath.Base(filepath.Dir(path)))
	})
	if err != nil {
		return nil, err
	}

	sort.Slice(scan.Keywords, func(i, j int) bool {
		if scan.Keywords[i].Service != scan.Keywords[j].Service {
			return scan.Keywords[i].Service < scan.Keywords[j].Service
		}
		return scan.Keywords[i].Endpoint < scan.Keywords[j].Endpoint
	})
	sort.Slice(scan.Findings, func(i, j int) bool {
		if scan.Findings[i].File != scan.Findings[j].File {
			return scan.Findings[i].File < scan.Findings[j].File
		}
		return scan.Findings[i].Line < scan.Findings[j].Line
	})
	return scan, nil
}

func scanFile(scan *Scan, fset *token.FileSet, path, service string) error {
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Name == nil || fn.Body == nil {
			continue
		}
		name := fn.Name.Name
		if !strings.HasPrefix(name, "Execute") || name == "Execute" {
			continue
		}
		kw := Keyword{
			Service:  service,
			Endpoint: CamelToKebab(strings.TrimPrefix(name, "Execute")),
			Source:   fmt.Sprintf("%s:%d", path, fset.Position(fn.Pos()).Line),
		}
		extract(scan, fset, path, fn.Body, firstParam(fn), &kw)
		scan.Keywords = append(scan.Keywords, kw)
	}
	return nil
}

// CamelToKebab converts an exported method suffix to its endpoint form:
// GetProduct -> get-product, GetHTTPStatus -> get-http-status.
func CamelToKebab(s string) string {
	var b strings.Builder
	runes := []rune(s)
	for i, r := range runes {
		if !unicodeIsUpper(r) {
			b.WriteRune(r)
			continue
		}
		if i > 0 {
			prev := runes[i-1]
			nextLower := i+1 < len(runes) && !unicodeIsUpper(runes[i+1])
			if !unicodeIsUpper(prev) || nextLower {
				b.WriteByte('-')
			}
		}
		b.WriteRune(r + ('a' - 'A'))
	}
	return b.String()
}

func unicodeIsUpper(r rune) bool { return r >= 'A' && r <= 'Z' }

func firstParam(fn *ast.FuncDecl) string {
	if fn.Type.Params == nil {
		return ""
	}
	for _, f := range fn.Type.Params.List {
		if len(f.Names) > 0 {
			return f.Names[0].Name
		}
	}
	return ""
}

func appendUnique(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}
