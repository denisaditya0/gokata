package serve

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// runClock owns one run's deadline and lets it be changed while the run is
// live. The limit is measured from the run's first execution step.
type runClock struct {
	mu      sync.Mutex
	started time.Time
	limit   time.Duration
	max     time.Duration
	timer   *time.Timer
	cancel  context.CancelCauseFunc
}

func newRunClock(cancel context.CancelCauseFunc, limit, max time.Duration) *runClock {
	c := &runClock{started: time.Now(), limit: limit, max: max, cancel: cancel}
	c.armLocked()
	return c
}

func (c *runClock) stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.timer != nil {
		c.timer.Stop()
	}
}

func (c *runClock) current() (limit, remaining time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.limit, c.limit - time.Since(c.started)
}

// set replaces the limit. A limit in the past is refused: the run is already
// out of time by definition.
func (c *runClock) set(limit time.Duration) (time.Duration, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if limit <= time.Since(c.started) {
		return 0, fmt.Errorf("deadline %s has already passed", limit)
	}
	if c.max > 0 && limit > c.max {
		return 0, fmt.Errorf("deadline %s exceeds the server maximum %s", limit, c.max)
	}
	c.limit = limit
	if c.timer != nil {
		c.timer.Stop()
	}
	c.armLocked()
	return limit, nil
}

// armLocked schedules the cancel cause for the current limit; the caller holds
// the lock or has not shared the clock yet.
func (c *runClock) armLocked() {
	remaining := c.limit - time.Since(c.started)
	if remaining <= 0 {
		remaining = time.Nanosecond
	}
	c.timer = time.AfterFunc(remaining, c.fire)
}

func (c *runClock) fire() {
	c.mu.Lock()
	limit := c.limit
	c.mu.Unlock()
	c.cancel(fmt.Errorf("%w after %s", errRunTimeout, limit))
}
