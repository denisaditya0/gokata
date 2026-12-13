package astx

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"
)

// draft collects what one region of code touches; it is used for the
// unconditional part of a method and for each condition branch.
type draft struct {
	Requires []string
	Produces []string
	Fixtures []string
	Asserts  []Assert
}

func (d *draft) mergeInto(kw *Keyword) {
	for _, v := range d.Requires {
		kw.Requires = appendUnique(kw.Requires, v)
	}
	for _, v := range d.Produces {
		kw.Produces = appendUnique(kw.Produces, v)
	}
	for _, v := range d.Fixtures {
		kw.Fixtures = appendUnique(kw.Fixtures, v)
	}
	kw.Asserts = append(kw.Asserts, d.Asserts...)
}

func extract(scan *Scan, fset *token.FileSet, path string, body *ast.BlockStmt, condParam string, kw *Keyword) {
	shared := &draft{}

	ast.Inspect(body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.SwitchStmt:
			if id, ok := node.Tag.(*ast.Ident); ok && id.Name == condParam {
				collectBranches(scan, fset, path, node, kw)
				return false // branches handled; do not double-visit
			}
		case *ast.CallExpr:
			handleCall(scan, fset, path, node, shared)
		}
		return true
	})

	shared.mergeInto(kw)
}

func collectBranches(scan *Scan, fset *token.FileSet, path string, sw *ast.SwitchStmt, kw *Keyword) {
	for _, stmt := range sw.Body.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}

		var conds []string
		for _, e := range cc.List {
			if s, ok := stringLit(e); ok {
				conds = append(conds, s)
				continue
			}
			scan.Findings = append(scan.Findings, Finding{
				Code:    "K007",
				File:    path,
				Line:    fset.Position(e.Pos()).Line,
				Message: "non-literal case; the condition is invisible to static checks — declare it with RegisterConditions",
			})
		}
		isDefault := len(cc.List) == 0
		if isDefault {
			conds = []string{"default"}
		}

		for _, cond := range conds {
			d := &draft{}
			for _, st := range cc.Body {
				ast.Inspect(st, func(n ast.Node) bool {
					if call, ok := n.(*ast.CallExpr); ok {
						handleCall(scan, fset, path, call, d)
					}
					return true
				})
			}
			kw.Branches = append(kw.Branches, Branch{
				Condition: cond,
				Requires:  d.Requires,
				Produces:  d.Produces,
				Fixtures:  d.Fixtures,
				Asserts:   d.Asserts,
			})
			if !isDefault {
				kw.Conditions = appendUnique(kw.Conditions, cond)
			}
			d.mergeInto(kw)
		}
	}
}

func handleCall(scan *Scan, fset *token.FileSet, path string, call *ast.CallExpr, d *draft) {
	sel, name := callee(call)
	if name == "" {
		return
	}
	firstArg := func() (string, bool) {
		if len(call.Args) == 0 {
			return "", false
		}
		return stringLit(call.Args[0])
	}

	switch {
	case name == "Set":
		if s, ok := firstArg(); ok {
			d.Produces = appendUnique(d.Produces, s)
		}
	case name == "Get", name == "GetString", name == "GetInt", name == "Has":
		if s, ok := firstArg(); ok {
			d.Requires = appendUnique(d.Requires, s)
		}
	case name == "TD", name == "TDString", name == "TDInt", name == "TDBool", name == "HasTD":
		if s, ok := firstArg(); ok {
			d.Fixtures = appendUnique(d.Fixtures, s)
		}
	case name == "Expect", name == "Eventually", name == "Consistently":
		if isGomega(sel) {
			scan.Findings = append(scan.Findings, Finding{
				Code:    "K006",
				File:    path,
				Line:    fset.Position(call.Pos()).Line,
				Message: "raw Gomega in keyword code; use support.Validate* or support.Assert",
			})
		}
	case strings.HasPrefix(name, "Validate"):
		if a, ok := assertFor(name, call, fset); ok {
			d.Asserts = append(d.Asserts, a)
		}
	}
}

func callee(call *ast.CallExpr) (*ast.SelectorExpr, string) {
	switch f := call.Fun.(type) {
	case *ast.SelectorExpr:
		return f, f.Sel.Name
	case *ast.Ident:
		return nil, f.Name
	}
	return nil, ""
}

// isGomega is true for `Expect(...)` (dot import) and `gomega.Expect(...)`.
func isGomega(sel *ast.SelectorExpr) bool {
	if sel == nil {
		return true
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && strings.EqualFold(id.Name, "gomega")
}

func assertFor(name string, call *ast.CallExpr, fset *token.FileSet) (Assert, bool) {
	a := Assert{Line: fset.Position(call.Pos()).Line}
	arg := func(i int) ast.Expr {
		if i < len(call.Args) {
			return call.Args[i]
		}
		return nil
	}
	pathArg := func(i int) string {
		s, _ := stringLit(arg(i))
		return s
	}

	switch name {
	case "ValidateStatusCode":
		a.Kind, a.Expected = "status", valueOf(arg(1))
	case "ValidateResponseBody":
		a.Kind, a.Path = "field", pathArg(1)
	case "ValidateBodyField":
		a.Kind, a.Path, a.Expected = "field", pathArg(1), valueOf(arg(2))
	case "ValidateErrorMessage":
		a.Kind, a.Expected = "error", valueOf(arg(1))
	case "ValidateJMESPathValue":
		a.Kind, a.Path, a.Expected = "jmespath", pathArg(1), valueOf(arg(2))
	case "ValidateJMESPathExists":
		a.Kind, a.Path = "jmespath", pathArg(1)
	case "ValidateJMESPathNotEmpty":
		a.Kind, a.Path = "not-empty", pathArg(1)
	case "ValidateJMESPathGreaterThan":
		a.Kind, a.Path, a.Expected = "gt", pathArg(1), valueOf(arg(2))
	default:
		return a, false
	}
	return a, true
}

func stringLit(e ast.Expr) (string, bool) {
	bl, ok := e.(*ast.BasicLit)
	if !ok || bl.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(bl.Value)
	return s, err == nil
}

// valueOf returns the literal value of an expression, or nil when it is not a
// literal (a computed expression is the scan's job, not the AST's).
func valueOf(e ast.Expr) any {
	if e == nil {
		return nil
	}
	if s, ok := stringLit(e); ok {
		return s
	}
	if bl, ok := e.(*ast.BasicLit); ok {
		switch bl.Kind {
		case token.INT:
			if v, err := strconv.ParseInt(bl.Value, 0, 64); err == nil {
				return v
			}
		case token.FLOAT:
			if v, err := strconv.ParseFloat(bl.Value, 64); err == nil {
				return v
			}
		}
	}
	if id, ok := e.(*ast.Ident); ok {
		switch id.Name {
		case "true":
			return true
		case "false":
			return false
		}
	}
	return nil
}
