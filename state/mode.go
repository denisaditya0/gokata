package state

import (
	"fmt"
	"os"
	"strings"
)

// Mode is what the engine does. Exactly one is active per run (DESIGN §3.1).
type Mode string

const (
	Validate Mode = "validate" // parse + lint the suite model; no execution
	Scan     Mode = "scan"     // run stubs; record assertions and dataflow
	Dry      Mode = "dry"      // same execution path as scan; rehearsal intent
	Real     Mode = "real"     // execute against the network; assertions enforced
)

// Emit names an artifact a run writes. Emits are orthogonal to the mode
// (DESIGN §3.2): a mode decides behavior, an emit decides files.
type Emit string

const (
	EmitGraph     Emit = "graph"
	EmitMindmap   Emit = "mindmap"
	EmitDataflow  Emit = "dataflow"
	EmitCoverage  Emit = "coverage"
	EmitDashboard Emit = "dashboard"
	EmitEvents    Emit = "events"
	EmitSuite     Emit = "suite"
	EmitReport    Emit = "report"
)

var (
	mode  = resolveMode(os.Getenv)
	emits = resolveEmits(os.Getenv)
)

// CurrentMode returns the active mode.
func CurrentMode() Mode { return mode }

// IsReal reports whether steps run against the network.
func IsReal() bool { return mode == Real }

// Recording reports whether this is a non-real run: HTTP is stubbed and
// assertions are recorded instead of enforced.
func Recording() bool { return !IsReal() }

// IsScan reports whether the run is collecting model detail (scan or dry).
func IsScan() bool { return mode == Scan || mode == Dry }

// HasEmit reports whether the run should produce the given artifact.
func HasEmit(e Emit) bool { return emits[e] }

// resolveMode reads GOKATA_MODE first, then the legacy flags (DESIGN §3.1).
func resolveMode(getenv func(string) string) Mode {
	if raw := strings.TrimSpace(getenv("GOKATA_MODE")); raw != "" {
		switch m := Mode(raw); m {
		case Validate, Scan, Dry, Real:
			return m
		default:
			panic(fmt.Sprintf("gokata: unknown GOKATA_MODE %q (valid: validate, scan, dry, real)", raw))
		}
	}
	if getenv("LIST_MODE") == "true" {
		return Validate
	}
	if getenv("DRY_RUN") == "true" {
		return Scan
	}
	return Real
}

// resolveEmits reads GOKATA_EMIT, then the legacy flags. Kept one release.
func resolveEmits(getenv func(string) string) map[Emit]bool {
	set := map[Emit]bool{}
	for _, raw := range strings.Split(getenv("GOKATA_EMIT"), ",") {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		switch {
		case name == string(EmitReport), strings.HasPrefix(name, string(EmitReport)+":"):
			set[EmitReport] = true
		case Emit(name) == EmitGraph, Emit(name) == EmitMindmap,
			Emit(name) == EmitDataflow, Emit(name) == EmitCoverage,
			Emit(name) == EmitDashboard, Emit(name) == EmitEvents,
			Emit(name) == EmitSuite:
			set[Emit(name)] = true
		default:
			panic(fmt.Sprintf("gokata: unknown emit %q (valid: graph, mindmap, dataflow, coverage, dashboard, events, suite, report[:format])", name))
		}
	}
	if getenv("GRAPH_MODE") == "true" {
		set[EmitGraph] = true
		set[EmitMindmap] = true
	}
	if getenv("EVENTS_FILE") != "" || getenv("GOKATA_EVENTS_FILE") != "" {
		set[EmitEvents] = true
	}
	return set
}
