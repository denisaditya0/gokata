package suite

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strconv"
)

// LoadAuthored reads scenarios from the configured authoring surface. Go mode
// derives the model from RunScenarios registrations; YAML mode parses files.
func LoadAuthored(source, yamlDir, goDir string) ([]Scenario, error) {
	if source == "go" {
		return LoadScenarioGoDir(goDir)
	}
	return LoadScenarioDir(yamlDir)
}

// LoadScenarioGoDir builds the suite model from suite.RunScenarios calls in Go
// source. Fixtures still live in tests/data and are resolved at run time.
func LoadScenarioGoDir(dir string) ([]Scenario, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	var out []Scenario
	vars := map[string][]Scenario{}
	for _, path := range paths {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			if assign, ok := node.(*ast.AssignStmt); ok && len(assign.Lhs) > 0 && len(assign.Rhs) > 0 {
				if ident, ok := assign.Lhs[0].(*ast.Ident); ok {
					if lit, ok := assign.Rhs[0].(*ast.CompositeLit); ok {
						vars[ident.Name] = scenarioList(lit, "")
					}
				}
			}
			call, ok := node.(*ast.CallExpr)
			if !ok || !isRunScenarios(call.Fun) || len(call.Args) < 2 {
				return true
			}
			service := stringLiteral(call.Args[0])
			var list []Scenario
			switch arg := call.Args[1].(type) {
			case *ast.CompositeLit:
				list = scenarioList(arg, service)
			case *ast.Ident:
				list = vars[arg.Name]
				for i := range list {
					list[i].Service = service
				}
			}
			out = append(out, list...)
			return true
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: no RunScenarios registrations found", dir)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func scenarioList(lit *ast.CompositeLit, service string) []Scenario {
	var out []Scenario
	for _, element := range lit.Elts {
		inner, ok := element.(*ast.CompositeLit)
		if !ok {
			continue
		}
		if sc := scenarioFromLiteral(inner); sc.Name != "" {
			sc.Service = service
			out = append(out, sc)
		}
	}
	return out
}

func isRunScenarios(fun ast.Expr) bool {
	switch value := fun.(type) {
	case *ast.SelectorExpr:
		return value.Sel.Name == "RunScenarios"
	case *ast.Ident:
		return value.Name == "RunScenarios"
	}
	return false
}

func scenarioFromLiteral(lit *ast.CompositeLit) Scenario {
	var sc Scenario
	for _, element := range lit.Elts {
		kv, ok := element.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch key.Name {
		case "Name":
			sc.Name = stringLiteral(kv.Value)
		case "Data":
			sc.Data = stringLiteral(kv.Value)
		case "Serial":
			if ident, ok := kv.Value.(*ast.Ident); ok {
				sc.Serial = ident.Name == "true"
			}
		case "Ordered":
			if ident, ok := kv.Value.(*ast.Ident); ok {
				sc.Ordered = ident.Name == "true"
			}
		case "Labels":
			sc.Labels = stringMap(kv.Value)
		case "Before":
			sc.Before = stepsFromLiteral(kv.Value)
		case "Steps":
			sc.Steps = stepsFromLiteral(kv.Value)
		case "After":
			sc.After = stepsFromLiteral(kv.Value)
		case "Defer":
			sc.Defer = stepsFromLiteral(kv.Value)
		}
	}
	return sc
}

func stepsFromLiteral(expr ast.Expr) []Step {
	list, ok := expr.(*ast.CompositeLit)
	if !ok {
		return nil
	}
	var steps []Step
	for _, element := range list.Elts {
		lit, ok := element.(*ast.CompositeLit)
		if !ok {
			continue
		}
		var step Step
		for _, field := range lit.Elts {
			kv, ok := field.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			key, ok := kv.Key.(*ast.Ident)
			if !ok {
				continue
			}
			switch key.Name {
			case "Endpoint":
				step.Endpoint = stringLiteral(kv.Value)
			case "Service":
				step.Service = stringLiteral(kv.Value)
			case "Condition":
				step.Condition = stringLiteral(kv.Value)
			}
		}
		steps = append(steps, step)
	}
	return steps
}

func stringMap(expr ast.Expr) map[string][]string {
	list, ok := expr.(*ast.CompositeLit)
	if !ok {
		return nil
	}
	out := map[string][]string{}
	for _, element := range list.Elts {
		kv, ok := element.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		values, ok := kv.Value.(*ast.CompositeLit)
		if !ok {
			continue
		}
		for _, value := range values.Elts {
			if text := stringLiteral(value); text != "" {
				out[stringLiteral(kv.Key)] = append(out[stringLiteral(kv.Key)], text)
			}
		}
	}
	return out
}

func stringLiteral(expr ast.Expr) string {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return ""
	}
	value, err := strconv.Unquote(lit.Value)
	if err != nil {
		return ""
	}
	return value
}
