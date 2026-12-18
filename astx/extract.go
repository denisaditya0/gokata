package astx

import (
	"fmt"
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
	// The flat rollup is a union across branches: drop duplicates so a shared
	// assert (same kind/path/expected) is listed once.
	for _, a := range d.Asserts {
		if !containsAssert(kw.Asserts, a) {
			kw.Asserts = append(kw.Asserts, a)
		}
	}
}

func containsAssert(list []Assert, a Assert) bool {
	for _, x := range list {
		if x.Kind == a.Kind && x.Path == a.Path && fmt.Sprint(x.Expected) == fmt.Sprint(a.Expected) {
			return true
		}
	}
	return false
}

func extract(scan *Scan, fset *token.FileSet, path string, body *ast.BlockStmt, condParam string, kw *Keyword) {
	shared := &draft{}
	ctxVars := contextVars(body)

	ast.Inspect(body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.SwitchStmt:
			if id, ok := node.Tag.(*ast.Ident); ok && id.Name == condParam {
				collectBranches(scan, fset, path, node, kw, ctxVars, condParam)
				return false // branches handled; do not double-visit
			}
		case *ast.CallExpr:
			handleCall(scan, fset, path, node, shared, ctxVars)
		}
		return true
	})

	shared.mergeInto(kw)
}

// contextVars finds identifiers bound from Ctx()/state.Ctx(), so only those
// receivers are treated as test-context access. A `map.Set` must not count.
func contextVars(body *ast.BlockStmt) map[string]bool {
	vars := map[string]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		assign, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for i, rhs := range assign.Rhs {
			call, ok := rhs.(*ast.CallExpr)
			if !ok {
				continue
			}
			if _, name := callee(call); name != "Ctx" {
				continue
			}
			if i < len(assign.Lhs) {
				if id, ok := assign.Lhs[i].(*ast.Ident); ok {
					vars[id.Name] = true
				}
			}
		}
		return true
	})
	return vars
}

func isContextReceiver(sel *ast.SelectorExpr, vars map[string]bool) bool {
	switch x := sel.X.(type) {
	case *ast.Ident:
		return vars[x.Name] || x.Name == "ctx"
	case *ast.CallExpr:
		_, name := callee(x)
		return name == "Ctx"
	}
	return false
}

func collectBranches(scan *Scan, fset *token.FileSet, path string, sw *ast.SwitchStmt, kw *Keyword, ctxVars map[string]bool, condParam string) {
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
					switch node := n.(type) {
					case *ast.SwitchStmt:
						// A nested switch on the condition is invisible to the
						// branch model; say so instead of dropping it.
						if id, ok := node.Tag.(*ast.Ident); ok && id.Name == condParam {
							scan.Findings = append(scan.Findings, Finding{
								Code:    "K007",
								File:    path,
								Line:    fset.Position(node.Pos()).Line,
								Message: "nested switch on the condition inside a case; inner conditions are not analyzed",
							})
						}
					case *ast.CallExpr:
						handleCall(scan, fset, path, node, d, ctxVars)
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

func handleCall(scan *Scan, fset *token.FileSet, path string, call *ast.CallExpr, d *draft, ctxVars map[string]bool) {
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
		if sel == nil || !isContextReceiver(sel, ctxVars) {
			return
		}
		if s, ok := firstArg(); ok {
			d.Produces = appendUnique(d.Produces, s)
		}
	case name == "Get", name == "GetString", name == "GetInt", name == "Has":
		if sel == nil || !isContextReceiver(sel, ctxVars) {
			return
		}
		if s, ok := firstArg(); ok {
			d.Requires = appendUnique(d.Requires, s)
		}
	case name == "TD", name == "TDString", name == "TDInt", name == "TDBool", name == "HasTD":
		if sel == nil || !isContextReceiver(sel, ctxVars) {
			return
		}
		if s, ok := firstArg(); ok {
			d.Fixtures = appendUnique(d.Fixtures, s)
		}
	case isValidator(sel, name):
		if a, ok := assertFor(name, call, fset); ok {
			d.Asserts = append(d.Asserts, a)
		}
	case name == "Expect", name == "Eventually", name == "Consistently":
		if isGomega(sel) {
			scan.Findings = append(scan.Findings, Finding{
				Code:    "K006",
				File:    path,
				Line:    fset.Position(call.Pos()).Line,
				Message: "raw Gomega in keyword code; use validate.* or checks.Assert",
			})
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

// isValidator matches validate.<Name> calls and the legacy Validate* names
// kept for older fixtures.
func isValidator(sel *ast.SelectorExpr, name string) bool {
	if strings.HasPrefix(name, "Validate") {
		return true
	}
	if sel == nil {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == "validate"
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
	case "ValidateStatusCode", "StatusCode":
		a.Kind, a.Expected = "status", valueOf(arg(1))
	case "ValidateResponseBody", "HasField":
		a.Kind, a.Path = "field", pathArg(1)
	case "ValidateBodyField", "BodyField":
		a.Kind, a.Path, a.Expected = "field", pathArg(1), valueOf(arg(2))
	case "ValidateErrorMessage", "ErrorMessage":
		a.Kind, a.Expected = "error", valueOf(arg(1))
	case "ValidateJMESPathValue", "JMESPathValue":
		a.Kind, a.Path, a.Expected = "jmespath", pathArg(1), valueOf(arg(2))
	case "ValidateJMESPathExists", "JMESPathExists":
		a.Kind, a.Path = "jmespath", pathArg(1)
	case "ValidateJMESPathNotEmpty", "JMESPathNotEmpty":
		a.Kind, a.Path = "not-empty", pathArg(1)
	case "ValidateJMESPathGreaterThan", "JMESPathGreaterThan":
		a.Kind, a.Path, a.Expected = "gt", pathArg(1), valueOf(arg(2))
	case "Header":
		a.Kind, a.Path, a.Expected = "header", pathArg(1), valueOf(arg(2))
	case "Contains":
		a.Kind, a.Expected = "contains", valueOf(arg(1))
	case "Regex":
		a.Kind, a.Expected = "regex", valueOf(arg(1))
	case "Length":
		a.Kind, a.Path, a.Expected = "length", pathArg(1), valueOf(arg(2))
	case "Latency":
		a.Kind, a.Expected = "latency", valueOf(arg(1))
	case "Schema":
		a.Kind = "schema"
	case "Eventually":
		a.Kind = "eventually"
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
