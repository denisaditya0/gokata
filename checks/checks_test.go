package checks

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/state"
)

// captureEvents opens a fresh stream for one test and returns a reader that
// closes it and decodes every record.
func captureEvents(t *testing.T) func() []events.Record {
	t.Helper()
	path := filepath.Join(t.TempDir(), "events.jsonl")
	t.Setenv("GOKATA_EVENTS_FILE", path)
	events.InitEvents()
	return func() []events.Record {
		t.Helper()
		events.CloseEvents()
		records, err := events.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return records
	}
}

func decodeCheck(t *testing.T, r events.Record) Check {
	t.Helper()
	var c Check
	if err := json.Unmarshal(r.Data, &c); err != nil {
		t.Fatalf("decode check: %v", err)
	}
	return c
}

func TestRealCheckerEmitsPassedCheck(t *testing.T) {
	read := captureEvents(t)
	state.SetCurrentStepRef(state.StepRef{
		Name: "hit x", Service: "a", Endpoint: "x", Condition: "ok",
	})

	RealChecker{}.Check(Check{Kind: "status", Expected: 200, Actual: 200, Desc: "status is 200"},
		func() {})

	records := read()
	if len(records) != 1 || records[0].Type != events.EventAssertion {
		t.Fatalf("records = %+v", records)
	}
	c := decodeCheck(t, records[0])
	if !c.Passed || c.Kind != "status" || c.Step != "hit x" || c.Service != "a" {
		t.Errorf("check = %+v", c)
	}
}

func TestRealCheckerEmitsFailedCheckAndRepanics(t *testing.T) {
	read := captureEvents(t)

	var recovered any
	func() {
		defer func() { recovered = recover() }()
		RealChecker{}.Check(Check{Kind: "status", Expected: 201, Actual: 200},
			func() { panic("boom") })
	}()
	if recovered == nil {
		t.Fatal("panic was not re-raised")
	}

	records := read()
	if len(records) != 1 || records[0].Type != events.EventAssertion {
		t.Fatalf("records = %+v", records)
	}
	c := decodeCheck(t, records[0])
	if c.Passed || c.Kind != "status" || c.Expected != float64(201) {
		t.Errorf("check = %+v", c)
	}
}

func TestRealCheckerWithoutAssertDoesNothing(t *testing.T) {
	read := captureEvents(t)
	RealChecker{}.Check(Check{Kind: "status"}, nil)
	if records := read(); len(records) != 0 {
		t.Errorf("records = %+v, want none", records)
	}
}

func TestDryCheckerRecordsWithoutAsserting(t *testing.T) {
	read := captureEvents(t)
	DryChecker{}.Check(Check{Kind: "status", Expected: 200, Actual: 500, Desc: "status is 200"},
		func() { t.Fatal("dry checker ran the assertion") })

	records := read()
	if len(records) != 1 || records[0].Type != events.EventAssertion {
		t.Fatalf("records = %+v", records)
	}
	c := decodeCheck(t, records[0])
	if !c.Passed || c.Actual != nil || c.Expected != float64(200) {
		t.Errorf("check = %+v", c)
	}
}

func TestAssertionFillsStepAtConstruction(t *testing.T) {
	state.SetCurrentStepRef(state.StepRef{
		Name: "hit x", Service: "a", Endpoint: "x", Condition: "ok",
	})
	c := Assertion("status", "", 200, 200, "status is 200")
	if c.Step != "hit x" || c.Service != "a" || c.Endpoint != "x" || c.Condition != "ok" {
		t.Errorf("check = %+v", c)
	}
}
