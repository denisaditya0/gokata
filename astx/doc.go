// Package astx extracts keyword details from Go source without executing it
// (D11): endpoints from Execute* methods, conditions from literal switch
// cases, context keys from state Set/Get/TD calls, fixture keys, and
// convention lints (K006 raw-Gomega usage).
//
// It mirrors what Ginkgo's own ginkgo/outline does with go/ast for specs.
// Phase 1 implements the extraction; the package exists now so the import
// path is frozen from day one (§2.3).
package astx
