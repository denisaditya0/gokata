// Command gokata-mcp serves the agentic authoring tools over MCP/stdio.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/mcp"
	"github.com/denisaditya0/gokata/report"
	"github.com/denisaditya0/gokata/serve"
	"github.com/denisaditya0/gokata/store"
)

var version = "dev"

func main() {
	root := flag.String("root", ".", "workspace root")
	scenarios := flag.String("scenarios", "scenarios", "scenario dir")
	steps := flag.String("steps", "tests/steps", "keyword source dir")
	storeDir := flag.String("store", "reports", "run store directory")
	binary := flag.String("binary", "", "compiled suite binary (enables run tools)")
	configPath := flag.String("config", "", "config file (default: search upward)")
	dataEnv := flag.String("data-env", "", "fixture environment passed to the suite (e.g. sit)")
	flag.Parse()

	base, err := filepath.Abs(*root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gokata-mcp: %v\n", err)
		os.Exit(1)
	}
	cfg, err := config.Load(resolve(base, *configPath))
	if err != nil {
		fmt.Fprintf(os.Stderr, "gokata-mcp: %v\n", err)
		os.Exit(1)
	}
	templateRoot := base
	if cfg.Path != "" {
		templateRoot = filepath.Dir(cfg.Path)
	}
	if err := report.ApplyTemplates(cfg.Plugins, templateRoot); err != nil {
		fmt.Fprintf(os.Stderr, "gokata-mcp: %v\n", err)
		os.Exit(1)
	}
	if plugin := cfg.Plugins["store"]; plugin != nil {
		if path, ok := plugin["path"].(string); ok && path != "" && !filepath.IsAbs(path) {
			plugin["path"] = resolve(base, path)
		}
	}
	st, err := store.FromConfig(cfg.Plugins, resolve(base, *storeDir))
	if err != nil {
		fmt.Fprintf(os.Stderr, "gokata-mcp: %v\n", err)
		os.Exit(1)
	}
	if closer, ok := st.(interface{ Close() error }); ok {
		defer closer.Close()
	}
	var runner serve.Runner
	if *binary != "" {
		runner = &serve.LocalRunner{
			Binary: resolve(base, *binary), Store: st,
			EventsOwner: cfg.Events.Owner, DataSource: cfg.Data.Source,
			DataEnv: *dataEnv, RunContext: cfg.RunContext,
		}
	}
	srv := &mcp.Server{
		Store:        st,
		Runner:       runner,
		ScenariosDir: resolve(base, *scenarios),
		StepsDir:     resolve(base, *steps),
		ConfigPath:   resolve(base, *configPath),
		Version:      version,
	}
	if err := mcp.Serve(os.Stdin, os.Stdout, os.Stderr, srv); err != nil {
		fmt.Fprintf(os.Stderr, "gokata-mcp: %v\n", err)
		os.Exit(1)
	}
}

func resolve(root, path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(root, path)
}
