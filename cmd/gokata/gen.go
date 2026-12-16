package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/denisaditya0/gokata/codegen"
	"github.com/denisaditya0/gokata/suite"
)

// runGen turns authored YAML into the authoritative Ginkgo registrations.
func runGen(args []string) int {
	fs := flag.NewFlagSet("gen", flag.ContinueOnError)
	dir := fs.String("scenarios", "scenarios", "authoring YAML directory")
	out := fs.String("out", filepath.Join("tests", "scenarios", "generated_test.go"), "generated Go file")
	testPackage := fs.String("package", "features_test", "package name for the generated Go file")
	if err := parseArgs(fs, args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "gen: unexpected arguments")
		return 2
	}
	scenarios, err := suite.LoadScenarioDir(*dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gen: %v\n", err)
		return 1
	}
	source, err := codegen.ScenariosWithPackage(scenarios, *testPackage)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gen: %v\n", err)
		return 1
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0755); err != nil {
		fmt.Fprintf(os.Stderr, "gen: %v\n", err)
		return 1
	}
	tmp, err := os.CreateTemp(filepath.Dir(*out), ".gen-*.go")
	if err != nil {
		fmt.Fprintf(os.Stderr, "gen: %v\n", err)
		return 1
	}
	name := tmp.Name()
	if _, err := tmp.Write(source); err != nil {
		tmp.Close()
		os.Remove(name)
		fmt.Fprintf(os.Stderr, "gen: %v\n", err)
		return 1
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		fmt.Fprintf(os.Stderr, "gen: %v\n", err)
		return 1
	}
	if err := os.Chmod(name, 0644); err != nil {
		os.Remove(name)
		fmt.Fprintf(os.Stderr, "gen: %v\n", err)
		return 1
	}
	if err := os.Rename(name, *out); err != nil {
		os.Remove(name)
		fmt.Fprintf(os.Stderr, "gen: %v\n", err)
		return 1
	}
	fmt.Printf("gen: wrote %s (%d scenarios)\n", filepath.ToSlash(*out), len(scenarios))
	return 0
}
