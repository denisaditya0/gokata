package support

import (
	"sync"
)

// Check is a single, structured expectation recorded by a validator. It is
// mode-agnostic: the same Check is produced whether we are in a real run or
// a dry run. Only how it is *reported* differs.
type Check struct {
	Step     string      `json:"step"`
	Kind     string      `json:"kind"`               // status | jmespath | not-empty | gt | field | error
	Path     string      `json:"path,omitempty"`     // jmespath / field path
	Expected interface{} `json:"expected,omitempty"` // expected value
	Actual   interface{} `json:"actual,omitempty"`   // observed value (real run only)
	Desc     string      `json:"desc,omitempty"`     // intent: "status is 200"
	Passed   bool        `json:"passed"`             // real run: true/false
}

// AssertFn is the actual Gomega check for a validator, deferred so it only runs
// in a real run. Validators build the structured Check *and* this closure,
// then hand both to the checker. This keeps mode-switching out of every
// validator while still using Gomega's real typed matchers.
type AssertFn func()

// Checker is the strategy that decides what happens to a Check. This is
// the seam that keeps `if DryRun` out of every validator:
//
//	real run -> RealChecker -> runs AssertFn() (Gomega; failure fails the spec)
//	dry run  -> DryChecker  -> records + emits the Check (never fails)
//
// Callers never branch on mode; they just call Check(...).
type Checker interface {
	Check(c Check, assert AssertFn)
}

var (
	checkerMu sync.RWMutex
	checker   Checker = &RealChecker{}
)

// Assert routes an assertion to the active checker.
func Assert(c Check, assert AssertFn) {
	checkerMu.RLock()
	r := checker
	checkerMu.RUnlock()
	r.Check(c, assert)
}

// SetChecker swaps the strategy.
func SetChecker(r Checker) {
	checkerMu.Lock()
	checker = r
	checkerMu.Unlock()
}

// InitMode selects the checker based on the run mode. Call once at suite start.
func InitMode() {
	if DryRun || ListMode {
		SetChecker(&DryChecker{})
	} else {
		SetChecker(&RealChecker{})
	}
}

// RealChecker performs the real Gomega assertion; a failure fails the spec.
type RealChecker struct{}

func (RealChecker) Check(c Check, assert AssertFn) {
	if c.Step == "" {
		c.Step = currentStep
	}
	if assert != nil {
		assert()
	}
}

// DryChecker records assertions without asserting, and emits an event so the
// scan can collect every validation a step would perform.
type DryChecker struct{}

func (DryChecker) Check(c Check, _ AssertFn) {
	if c.Step == "" {
		c.Step = currentStep
	}
	// In dry-run nothing is observed, so drop Actual and mark informational.
	c.Actual = nil
	c.Passed = true
	EmitEvent(EventAssertion, c)
}

// assertion builds a Check with the current step pre-filled. `desc` is the
// *intent* ("status is 200"), never a failure message.
func assertion(kind, path string, expected, actual interface{}, desc string) Check {
	return Check{
		Step:     currentStep,
		Kind:     kind,
		Path:     path,
		Expected: expected,
		Actual:   actual,
		Desc:     desc,
	}
}
