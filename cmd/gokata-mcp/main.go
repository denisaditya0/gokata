// Command gokata-mcp serves the agentic authoring tools over MCP/stdio.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/mcp"
	"github.com/denisaditya0/gokata/report"
	"github.com/denisaditya0/gokata/serve"
	"github.com/denisaditya0/gokata/store"
	_ "github.com/denisaditya0/gokata/store/sqlite"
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
	configFile := resolve(base, *configPath)
	if *configPath == "" {
		configFile = ""
		for _, name := range []string{"gokata.yml", "config.yaml"} {
			if _, err := os.Stat(filepath.Join(base, name)); err == nil {
				configFile = filepath.Join(base, name)
				break
			}
		}
		if configFile == "" {
			configFile = filepath.Join(base, "gokata.yml")
		}
	}
	cfg, err := config.LoadOrDefault(configFile)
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
		for _, key := range []string{"path", "dsn"} {
			value, ok := plugin[key].(string)
			if !ok || value == "" || filepath.IsAbs(value) {
				continue
			}
			// Connection strings and in-memory DSNs are not file paths.
			if key == "dsn" && (value == ":memory:" || strings.Contains(value, "://") || strings.Contains(value, "=")) {
				continue
			}
			prefix := ""
			if strings.HasPrefix(value, "file:") {
				prefix, value = "file:", strings.TrimPrefix(value, "file:")
			}
			plugin[key] = prefix + resolve(base, value)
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
			Binary: resolve(base, *binary), Store: st, Dir: base,
			EventsOwner: cfg.Events.Owner, DataSource: cfg.Data.Source,
			DataEnv: *dataEnv, RunContext: cfg.RunContext,
		}
	}
	srv := &mcp.Server{
		Store:        st,
		Runner:       runner,
		ScenariosDir: resolve(base, *scenarios),
		StepsDir:     resolve(base, *steps),
		ConfigPath:   configFile,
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
