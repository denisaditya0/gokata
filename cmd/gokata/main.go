// Command gokata is the CLI for the gokata test framework.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/denisaditya0/gokata/astx"
	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/lint"
	"github.com/denisaditya0/gokata/suite"
)

// version is stamped at release time via -ldflags "-X main.version=v0.1.0".
var version = "0.0.2-dev"

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		usage(os.Stderr)
		os.Exit(2)
	}
	switch args[0] {
	case "--version", "version":
		fmt.Printf("gokata %s (suite model v%d)\n", version, suite.ModelVersion)
	case "suite":
		os.Exit(runSuite(args[1:]))
	case "astx":
		os.Exit(runAstx(args[1:]))
	case "lint":
		os.Exit(runLint(args[1:]))
	case "--help", "-h", "help":
		usage(os.Stdout)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", args[0])
		usage(os.Stderr)
		os.Exit(2)
	}
}

func usage(w *os.File) {
	fmt.Fprintln(w, "usage: gokata <command> [args]")
	fmt.Fprintln(w, "  version           print CLI version and suite-model version")
	fmt.Fprintln(w, "  suite [path]      parse scenarios (dir or file, default ./scenarios) -> suite model JSON")
	fmt.Fprintln(w, "  suite --schema    print scenario.schema.json (linter layer 1)")
	fmt.Fprintln(w, "  astx [path]       extract keywords from Go source (default ./tests/steps)")
	fmt.Fprintln(w, "  lint              lint scenarios + keywords (flags: --json --scenarios DIR --steps DIR)")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "verbs lint | scan | run | serve | gen ship with their phases; see DESIGN.md §10.2")
}

// runLint implements `gokata lint`: K/E/W findings; exit 1 on errors.
func runLint(args []string) int {
	fs := flag.NewFlagSet("lint", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "print findings as JSON")
	scenarios := fs.String("scenarios", "scenarios", "scenario directory")
	steps := fs.String("steps", "tests/steps", "keyword source directory")
	configPath := fs.String("config", "", "config file (default: search for gokata.yml)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "lint: %v\n", err)
		return 1
	}
	report, err := lint.RunPathsWithConfig(*scenarios, *steps, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "lint: %v\n", err)
		return 1
	}

	if *jsonOut {
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "lint: render: %v\n", err)
			return 1
		}
		fmt.Println(string(data))
	} else {
		fmt.Print(report.Text())
	}

	if report.Errors > 0 {
		return 1
	}
	return 0
}

// runAstx implements `gokata astx`: static keyword extraction + findings.
func runAstx(args []string) int {
	path := "tests/steps"
	if len(args) > 0 {
		if len(args) > 1 || strings.HasPrefix(args[0], "-") {
			fmt.Fprintln(os.Stderr, "astx: usage: gokata astx [dir]")
			return 2
		}
		path = args[0]
	}
	scan, err := astx.ScanDir(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "astx: %v\n", err)
		return 1
	}
	data, err := json.MarshalIndent(scan, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "astx: render: %v\n", err)
		return 1
	}
	fmt.Println(string(data))
	return 0
}

// runSuite implements `gokata suite`: parse scenarios, or print the schema.
func runSuite(args []string) int {
	wantSchema := false
	path := ""
	for _, a := range args {
		switch {
		case a == "--schema":
			wantSchema = true
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(os.Stderr, "suite: unknown flag %q\n", a)
			return 2
		default:
			if path != "" {
				fmt.Fprintln(os.Stderr, "suite: only one path allowed")
				return 2
			}
			path = a
		}
	}

	if wantSchema {
		data, err := suite.ScenarioSchema()
		if err != nil {
			fmt.Fprintf(os.Stderr, "suite: schema: %v\n", err)
			return 1
		}
		fmt.Println(string(data))
		return 0
	}

	if path == "" {
		path = "scenarios"
	}
	info, err := os.Stat(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "suite: %v\n", err)
		return 1
	}

	var scenarios []suite.Scenario
	if info.IsDir() {
		scenarios, err = suite.LoadScenarioDir(path)
	} else {
		scenarios, err = suite.LoadScenarioFile(path)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "✗ %v\n", err)
		return 1
	}

	data, err := suite.BuildModel(scenarios).JSON()
	if err != nil {
		fmt.Fprintf(os.Stderr, "suite: render: %v\n", err)
		return 1
	}
	fmt.Println(string(data))
	return 0
}
