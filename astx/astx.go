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
	"strconv"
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
	Declared   []string `json:"declared,omitempty"`
	Conditions []string `json:"conditions,omitempty"`
	Branches   []Branch `json:"branches,omitempty"`
	// Flat rollups: the union across branches and unconditional code.
	Requires []string `json:"requires,omitempty"`
	Produces []string `json:"produces,omitempty"`
	Fixtures []string `json:"fixtures,omitempty"`
	Asserts  []Assert `json:"asserts,omitempty"`
	Source   string   `json:"source"`
}

// EffectiveConditions returns declared conditions when present, else the
// literal cases found in the source (D11).
func (k Keyword) EffectiveConditions() []string {
	if len(k.Declared) > 0 {
		return k.Declared
	}
	return k.Conditions
}

// ParseSource splits an astx "file:line" source into its path and 1-based line.
func ParseSource(source string) (string, int) {
	i := strings.LastIndex(source, ":")
	if i < 0 {
		return source, 0
	}
	line, err := strconv.Atoi(source[i+1:])
	if err != nil {
		return source, 0
	}
	return source[:i], line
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
	// Services lists every service directory that contains Go source, including
	// directories with no Execute* method (K005).
	Services []string `json:"services,omitempty"`
}

// ScanDir walks root and extracts every Execute* method as a keyword.
// Service names come from the directory holding the file.
func ScanDir(root string) (*Scan, error) {
	scan := &Scan{}
	fset := token.NewFileSet()
	declared := map[string][]string{} // service\x00endpoint -> conditions
	services := map[string]bool{}

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		service := filepath.Base(filepath.Dir(path))
		services[service] = true
		return scanFile(scan, declared, fset, path, service)
	})
	if err != nil {
		return nil, err
	}
	for name := range services {
		scan.Services = append(scan.Services, name)
	}
	sort.Strings(scan.Services)

	// Declarations may live in another file of the same package (usually
	// init.go), so they are applied after the whole walk.
	for i := range scan.Keywords {
		kw := &scan.Keywords[i]
		kw.Declared = declared[kw.Service+"\x00"+kw.Endpoint]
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

func scanFile(scan *Scan, declared map[string][]string, fset *token.FileSet, path, service string) error {
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	for endpoint, conds := range declaredConditions(file) {
		declared[service+"\x00"+endpoint] = conds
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
		endpoint := CamelToKebab(strings.TrimPrefix(name, "Execute"))
		condParam := firstParam(fn)
		if condParam == "" && fn.Type.Params != nil && len(fn.Type.Params.List) > 0 {
			scan.Findings = append(scan.Findings, Finding{
				Code:    "K007",
				File:    path,
				Line:    fset.Position(fn.Pos()).Line,
				Message: "condition parameter is unnamed; conditions and branches cannot be attributed",
			})
		}
		kw := Keyword{
			Service:  service,
			Endpoint: endpoint,
			Source:   fmt.Sprintf("%s:%d", path, fset.Position(fn.Pos()).Line),
		}
		extract(scan, fset, path, fn.Body, condParam, &kw)
		scan.Keywords = append(scan.Keywords, kw)
	}
	return nil
}

// declaredConditions reads RegisterConditions("endpoint", "cond", ...) calls,
// which normally live in init() (D11).
func declaredConditions(file *ast.File) map[string][]string {
	out := map[string][]string{}
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		_, name := callee(call)
		if name != "RegisterConditions" || len(call.Args) < 1 {
			return true
		}
		endpoint, ok := stringLit(call.Args[0])
		if !ok {
			return true
		}
		var conds []string
		for _, a := range call.Args[1:] {
			if s, ok := stringLit(a); ok {
				conds = append(conds, s)
			}
		}
		out[endpoint] = conds
		return true
	})
	return out
}

// CamelToKebab converts an exported method suffix to its endpoint form:
// GetProduct -> get-product, GetHTTPStatus -> get-http-status, GetHTTP2Status ->
// get-http2-status. A digit never starts a new word: only a lowercase letter
// ends an acronym.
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
			nextLower := i+1 < len(runes) && unicodeIsLower(runes[i+1])
			if !unicodeIsUpper(prev) || nextLower {
				b.WriteByte('-')
			}
		}
		b.WriteRune(r + ('a' - 'A'))
	}
	return b.String()
}

func unicodeIsUpper(r rune) bool { return r >= 'A' && r <= 'Z' }

func unicodeIsLower(r rune) bool { return r >= 'a' && r <= 'z' }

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
