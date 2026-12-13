// Command gokata is the CLI for the gokata test framework.
//
// Verb surface (lint | scan | run | serve | gen) arrives with its phase
// (§10.2); --version exists from v0.0.2 so every build is identifiable.
package main

import (
	"fmt"
	"os"

	"github.com/denisaditya0/gokata/suite"
)

// version is stamped at release time via -ldflags "-X main.version=v0.1.0".
var version = "0.0.2-dev"

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "--version" || os.Args[1] == "version") {
		fmt.Printf("gokata %s (suite model v%d)\n", version, suite.ModelVersion)
		return
	}
	fmt.Fprintln(os.Stderr, "usage: gokata --version | <verb> ...")
	fmt.Fprintln(os.Stderr, "verbs (lint | scan | run | serve | gen) ship with their phases; see DESIGN.md §10.2")
	os.Exit(2)
}
