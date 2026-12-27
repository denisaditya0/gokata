// Package checks is the assertion seam. Validators build a structured Check
// plus a deferred closure; the active Checker decides whether to run it
// (real run) or just record it (scan/dry run). No mode branch appears in validators.
package checks

import (
	"sync"

	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/state"
)

// Check is a single, structured expectation recorded by a validator. It is
// mode-agnostic: the same Check is produced whether we are in a real run or
// a dry run. Only how it is *reported* differs.
type Check struct {
	Step      string      `json:"step"`
	Service   string      `json:"service,omitempty"`
	Endpoint  string      `json:"endpoint,omitempty"`
	Condition string      `json:"condition,omitempty"`
	Kind      string      `json:"kind"`               // equal | exists | matches | status | field | error | jmespath | not-empty | gt | header | contains | regex | length | latency | schema | eventually
	Path      string      `json:"path,omitempty"`     // jmespath / field path
	Expected  interface{} `json:"expected,omitempty"` // expected value
	Actual    interface{} `json:"actual,omitempty"`   // observed value (real run only)
	Desc      string      `json:"desc,omitempty"`     // intent: "status is 200"
	Passed    bool        `json:"passed"`             // real run: true/false
}

// AssertFn is the actual Gomega check for a validator, deferred so it only runs
// in a real run. Validators build the structured Check *and* this closure,
// then hand both to the checker. This keeps mode-switching out of every
// validator while still using Gomega's real typed matchers.
type AssertFn func()

// Checker is the strategy that decides what happens to a Check. This is
// the seam that keeps mode branches out of every validator:
//
//	real run      -> RealChecker -> runs AssertFn() (Gomega; failure fails the spec)
//	scan/dry run  -> DryChecker  -> records + emits the Check (never fails)
//
// Callers never branch on mode; they just call Check(...).
type Checker interface {
	Check(c Check, assert AssertFn)
}

var (
	checkerMu sync.RWMutex
	checker   Checker = &RealChecker{}
	modeOnce  sync.Once
)

// Assert routes an assertion to the active checker. Mode is resolved on first
// use so a suite does not need hooks to select the checker.
func Assert(c Check, assert AssertFn) {
	modeOnce.Do(applyMode)
	checkerMu.RLock()
	r := checker
	checkerMu.RUnlock()
	r.Check(c, assert)
}

// SetChecker swaps the strategy.
func SetChecker(r Checker) {
	modeOnce.Do(func() {})
	checkerMu.Lock()
	checker = r
	checkerMu.Unlock()
}

// InitMode selects the checker based on the run mode. It is idempotent and
// called lazily by Assert, so hooks no longer have to call it.
func InitMode() { modeOnce.Do(applyMode) }

func applyMode() {
	checkerMu.Lock()
	defer checkerMu.Unlock()
	if state.Recording() {
		checker = &DryChecker{}
	} else {
		checker = &RealChecker{}
	}
}

// RealChecker performs the real Gomega assertion; a failure fails the spec.
// The Check is emitted either way: Ginkgo's failure is a panic, so a failed
// check is emitted on the way out and the panic is re-raised unchanged.
type RealChecker struct{}

func (RealChecker) Check(c Check, assert AssertFn) {
	c.fillStep()
	if assert == nil {
		return
	}
	c.Passed = true
	defer func() {
		if r := recover(); r != nil {
			c.Passed = false
			events.EmitEvent(events.EventAssertion, c)
			panic(r)
		}
		events.EmitEvent(events.EventAssertion, c)
	}()
	assert()
}

// DryChecker records assertions without asserting, and emits an event so the
// scan can collect every validation a step would perform.
type DryChecker struct{}

func (DryChecker) Check(c Check, _ AssertFn) {
	c.fillStep()
	// In dry-run nothing is observed, so drop Actual and mark informational.
	c.Actual = nil
	c.Passed = true
	events.EmitEvent(events.EventAssertion, c)
}

// fillStep copies the current step identity when a closure left it empty.
func (c *Check) fillStep() {
	if c.Step != "" {
		return
	}
	ref := state.CurrentStepRef()
	c.Step, c.Service, c.Endpoint, c.Condition = ref.Name, ref.Service, ref.Endpoint, ref.Condition
}

// Assertion builds a Check with the current step pre-filled. `desc` is the
// *intent* ("status is 200"), never a failure message.
func Assertion(kind, path string, expected, actual interface{}, desc string) Check {
	ref := state.CurrentStepRef()
	return Check{
		Step: ref.Name, Service: ref.Service,
		Endpoint: ref.Endpoint, Condition: ref.Condition,
		Kind: kind, Path: path, Expected: expected, Actual: actual, Desc: desc,
	}
}
