package serve

import (
	"sync"
	"time"
)

// runTimings records how long each run phase took, so "why did this take so
// long" is answerable after the run instead of from logs.
type runTimings struct {
	mu     sync.Mutex
	start  time.Time
	last   time.Time
	phases map[string]int64
}

func newRunTimings() *runTimings {
	now := time.Now()
	return &runTimings{start: now, last: now, phases: map[string]int64{}}
}

// mark closes the current phase and starts the next one.
func (t *runTimings) mark(phase string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	t.phases[phase] = now.Sub(t.last).Milliseconds()
	t.last = now
}

// snapshot returns the phases recorded so far plus the total.
func (t *runTimings) snapshot() map[string]int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make(map[string]int64, len(t.phases)+1)
	for name, ms := range t.phases {
		out[name] = ms
	}
	out["total"] = time.Since(t.start).Milliseconds()
	return out
}
