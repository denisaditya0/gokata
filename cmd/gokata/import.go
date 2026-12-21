package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/denisaditya0/gokata/astx"
	"github.com/denisaditya0/gokata/openapi"
)

// maxSpecBytes bounds an OpenAPI document; a spec is a local operator input
// but parsing is still not fed an unbounded file.
const maxSpecBytes = 16 << 20

// runImport scaffolds scenarios from an OpenAPI document. Unknown endpoints are
// reported, not hidden: the scaffold is where a keyword gets implemented.
func runImport(args []string) int {
	if len(args) > 0 && args[0] == "openapi" {
		args = args[1:]
	}
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	specPath := fs.String("spec", "", "OpenAPI 3 document (JSON or YAML)")
	service := fs.String("service", "", "service name for the generated scenarios and steps")
	steps := fs.String("steps", "tests/steps", "keyword source dir for the registry check")
	out := fs.String("out", "scenarios/openapi.yml", "scenario file to write")
	force := fs.Bool("force", false, "overwrite an existing scenario file")
	strict := fs.Bool("strict", false, "exit 3 when any finding is reported")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "import: unexpected arguments:", strings.Join(fs.Args(), " "))
		return 2
	}
	if *specPath == "" || *service == "" {
		fmt.Fprintln(os.Stderr, "import: --spec and --service are required")
		return 2
	}
	info, err := os.Stat(*specPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "import: %v\n", err)
		return 1
	}
	if info.Size() > maxSpecBytes {
		fmt.Fprintf(os.Stderr, "import: spec is larger than %d bytes\n", maxSpecBytes)
		return 1
	}
	data, err := os.ReadFile(*specPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "import: %v\n", err)
		return 1
	}
	spec, err := openapi.Load(data)
	if err != nil {
		fmt.Fprintf(os.Stderr, "import: %v\n", err)
		return 1
	}

	known := map[string]bool{}
	if scan, err := astx.ScanDir(*steps); err == nil {
		for _, keyword := range scan.Keywords {
			if keyword.Service == *service || keyword.Service == "" {
				known[keyword.Endpoint] = true
			}
		}
	} else {
		fmt.Fprintf(os.Stderr, "import: keyword scan skipped: %v\n", err)
	}

	scenarios, findings := openapi.Build(spec.Operations, *service, func(endpoint string) bool {
		return known[endpoint]
	})
	for _, finding := range findings {
		fmt.Fprintf(os.Stderr, "import: %s\n", finding)
	}
	if len(scenarios) == 0 {
		fmt.Fprintf(os.Stderr, "import: %d finding(s); no scenarios written\n", len(findings))
		if *strict && len(findings) > 0 {
			return 3
		}
		return 0
	}

	body, err := openapi.Marshal(scenarios)
	if err != nil {
		fmt.Fprintf(os.Stderr, "import: %v\n", err)
		return 1
	}
	path := *out
	if _, err := os.Stat(path); err == nil && !*force {
		fmt.Fprintf(os.Stderr, "import: %s exists; pass --force to overwrite\n", path)
		return 1
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		fmt.Fprintf(os.Stderr, "import: %v\n", err)
		return 1
	}
	if err := os.WriteFile(path, body, 0644); err != nil {
		fmt.Fprintf(os.Stderr, "import: %v\n", err)
		return 1
	}
	fmt.Printf("wrote %d scenario(s) to %s (%d finding(s))\n", len(scenarios), path, len(findings))
	if *strict && len(findings) > 0 {
		return 3
	}
	return 0
}
