package runner

import (
	"reflect"
	"testing"
)

func TestTimedOutFromBuildPhases(t *testing.T) {
	for _, steps := range [][]State{
		{Validating, Provisioning, TimedOut},
		{Validating, Provisioning, Building, TimedOut},
		{Validating, Provisioning, Building, Running, Collecting, TimedOut},
	} {
		m := New()
		for _, step := range steps {
			if err := m.Advance(step); err != nil {
				t.Fatalf("%v: %v", steps, err)
			}
		}
		if !m.State.Terminal() {
			t.Errorf("%v: %s is not terminal", steps, m.State)
		}
	}
}

func TestMachineHappyPath(t *testing.T) {
	m := New()
	if m.State != Queued || m.State.Terminal() {
		t.Fatalf("initial state = %s", m.State)
	}
	for _, to := range []State{Validating, Provisioning, Building, Running, Collecting, Passed} {
		if err := m.Advance(to); err != nil {
			t.Fatalf("advance to %s: %v", to, err)
		}
	}
	if !m.State.Terminal() || m.State != Passed {
		t.Errorf("final state = %s, want passed", m.State)
	}
	want := []State{Queued, Validating, Provisioning, Building, Running, Collecting, Passed}
	if !reflect.DeepEqual(m.History, want) {
		t.Errorf("history = %v, want %v", m.History, want)
	}
}

func TestMachineRejectsInvalidAndPostTerminal(t *testing.T) {
	m := New()
	if err := m.Advance(Building); err == nil {
		t.Error("queued -> building must be rejected")
	}
	if err := m.Advance(Validating); err != nil {
		t.Fatalf("valid advance failed: %v", err)
	}
	if err := m.Advance(Error); err != nil {
		t.Fatalf("validating -> error failed: %v", err)
	}
	if err := m.Advance(Running); err == nil {
		t.Error("terminal state must reject further advances")
	}
	if m.State != Error {
		t.Errorf("state changed after rejected advance: %s", m.State)
	}
}

func TestMachineInfraFailureFromEveryStage(t *testing.T) {
	for _, stage := range []State{Validating, Provisioning, Building, Running, Collecting} {
		m := New()
		order := []State{Validating, Provisioning, Building, Running, Collecting}
		for _, from := range order {
			if err := m.Advance(from); err != nil {
				t.Fatalf("advance to %s: %v", from, err)
			}
			if from == stage {
				break
			}
		}
		if err := m.Advance(Error); err != nil {
			t.Errorf("%s -> error: %v", stage, err)
		}
	}
}

func TestMachineOutcomeFromRunning(t *testing.T) {
	for _, terminal := range []State{Passed, Failed, TimedOut, Error, Cancelled} {
		m := New()
		for _, s := range []State{Validating, Provisioning, Building, Running} {
			if err := m.Advance(s); err != nil {
				t.Fatalf("advance to %s: %v", s, err)
			}
		}
		if err := m.Advance(terminal); err != nil {
			t.Errorf("running -> %s: %v", terminal, err)
		}
	}
}
