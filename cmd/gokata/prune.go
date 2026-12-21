package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/denisaditya0/gokata/workspace"
)

// runPrune removes stale workspace checkouts and build directories.
func runPrune(args []string) int {
	fs := flag.NewFlagSet("prune", flag.ContinueOnError)
	dir := fs.String("workspace", ".gokata/workspace", "workspace root for mirror, checkouts and build cache")
	older := fs.Duration("older-than", 168*time.Hour, "remove entries untouched for this long")
	dryRun := fs.Bool("dry-run", false, "report what would be removed")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *older <= 0 {
		fmt.Fprintln(os.Stderr, "prune: --older-than must be positive")
		return 2
	}
	root, err := filepath.Abs(*dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "prune: workspace: %v\n", err)
		return 1
	}
	ws, err := workspace.New(root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "prune: %v\n", err)
		return 1
	}
	result, err := ws.Prune(context.Background(), *older, *dryRun)
	if err != nil {
		fmt.Fprintf(os.Stderr, "prune: %v\n", err)
		return 1
	}
	prefix := "pruned"
	if *dryRun {
		prefix = "would prune"
	}
	fmt.Printf("%s %d checkout(s) and %d build director(ies) older than %s in %s\n",
		prefix, result.Checkouts, result.Binaries, *older, root)
	return 0
}
