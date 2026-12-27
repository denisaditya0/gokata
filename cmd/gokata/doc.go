package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/denisaditya0/gokata/config"
)

// runDoc generates documentation for gokata.yml from config/config.go.
func runDoc(args []string) int {
	fs := flag.NewFlagSet("doc", flag.ContinueOnError)
	outDir := fs.String("out", filepath.Join("docs", "gokata-yml"), "output directory for generated documentation")
	check := fs.Bool("check", false, "check whether generated docs are up to date without writing")
	if err := parseArgs(fs, args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "doc: unexpected arguments")
		return 2
	}
	dir, err := filepath.Abs(*outDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "doc: %v\n", err)
		return 1
	}
	if *check {
		stale, err := config.CheckPages(dir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "doc: check: %v\n", err)
			return 1
		}
		if len(stale) > 0 {
			fmt.Fprintf(os.Stderr, "doc: configuration documentation in %s is out of date: %v\n", dir, stale)
			fmt.Fprintln(os.Stderr, "run `gokata doc` to update generated pages")
			return 1
		}
		fmt.Printf("doc: configuration documentation in %s is up to date\n", dir)
		return 0
	}
	written, err := config.WritePages(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "doc: %v\n", err)
		return 1
	}
	fmt.Printf("doc: wrote %d documentation page(s) to %s\n", len(written), dir)
	return 0
}
