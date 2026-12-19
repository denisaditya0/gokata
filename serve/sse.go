package serve

import (
	"sync"
	"time"
)

const (
	sseMaxSubscribers = 16
	sseIdleTimeout    = 5 * time.Minute
)

// sseGate bounds concurrent event streams on one server and sets their idle
// timeout. limit/idle are zero-default overrides used by tests.
type sseGate struct {
	once  sync.Once
	slots chan struct{}
	limit int
	idle  time.Duration
}

func (g *sseGate) init() {
	g.once.Do(func() {
		limit := g.limit
		if limit <= 0 {
			limit = sseMaxSubscribers
		}
		g.slots = make(chan struct{}, limit)
	})
}

func (g *sseGate) acquire() bool {
	g.init()
	select {
	case g.slots <- struct{}{}:
		return true
	default:
		return false
	}
}

func (g *sseGate) release() {
	<-g.slots
}

func (g *sseGate) idleTimeout() time.Duration {
	if g.idle > 0 {
		return g.idle
	}
	return sseIdleTimeout
}
