// Command gokata-ls is the LSP server for scenario authoring.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/denisaditya0/gokata/astx"
	"github.com/denisaditya0/gokata/lsp"
)

func main() {
	root := flag.String("root", ".", "workspace root")
	steps := flag.String("steps", "", "keyword source dir (default: <root>/tests/steps)")
	flag.Parse()

	base, err := filepath.Abs(*root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gokata-ls: %v\n", err)
		os.Exit(1)
	}
	stepsDir := *steps
	if stepsDir == "" {
		stepsDir = filepath.Join(base, "tests", "steps")
	} else if !filepath.IsAbs(stepsDir) {
		stepsDir = filepath.Join(base, stepsDir)
	}
	scan, err := astx.ScanDir(stepsDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gokata-ls: %v\n", err)
		os.Exit(1)
	}
	if err := lsp.Serve(os.Stdin, os.Stdout, os.Stderr, lsp.BuildIndex(scan, base)); err != nil {
		fmt.Fprintf(os.Stderr, "gokata-ls: %v\n", err)
		os.Exit(1)
	}
}
