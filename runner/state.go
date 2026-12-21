package runner

import "fmt"

// State is one step of the run lifecycle (DESIGN §5.1). Test outcomes
// (passed/failed) are distinct from infra outcomes (error/timed_out/cancelled).
type State string

const (
	Queued       State = "queued"
	Validating   State = "validating"
	Provisioning State = "provisioning"
	Building     State = "building"
	Running      State = "running"
	Collecting   State = "collecting"

	Passed    State = "passed"
	Failed    State = "failed"
	Error     State = "error"
	TimedOut  State = "timed_out"
	Cancelled State = "cancelled"
)

var next = map[State][]State{
	Queued:       {Validating, Cancelled},
	Validating:   {Provisioning, Failed, Error, Cancelled},
	Provisioning: {Building, Error, TimedOut, Cancelled},
	Building:     {Running, Error, TimedOut, Cancelled},
	Running:      {Collecting, Passed, Failed, TimedOut, Error, Cancelled},
	Collecting:   {Passed, Failed, TimedOut, Error, Cancelled},
}

// Terminal reports whether a state ends a run.
func (s State) Terminal() bool {
	switch s {
	case Passed, Failed, Error, TimedOut, Cancelled:
		return true
	default:
		return false
	}
}

// Machine guards the transition graph. Every advance is checked; an invalid
// transition is an error, never a silent state change.
type Machine struct {
	State   State
	History []State
}

func New() *Machine {
	return &Machine{State: Queued, History: []State{Queued}}
}

func (m *Machine) Advance(to State) error {
	if m.State.Terminal() {
		return fmt.Errorf("runner: %s is terminal, cannot advance to %s", m.State, to)
	}
	for _, allowed := range next[m.State] {
		if allowed == to {
			m.State = to
			m.History = append(m.History, to)
			return nil
		}
	}
	return fmt.Errorf("runner: cannot advance from %s to %s", m.State, to)
}
