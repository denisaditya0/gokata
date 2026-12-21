package workspace

import (
	"context"
	"sync"
)

type telemetryKey struct{}

// Telemetry collects facts about one run's checkout and build. It travels on
// the context so the fetch and build signatures stay about git, not timing.
type Telemetry struct {
	mu    sync.Mutex
	facts map[string]any
}

func NewTelemetry() *Telemetry { return &Telemetry{facts: map[string]any{}} }

func (t *Telemetry) Set(name string, value any) {
	t.mu.Lock()
	t.facts[name] = value
	t.mu.Unlock()
}

func (t *Telemetry) Snapshot() map[string]any {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make(map[string]any, len(t.facts))
	for name, value := range t.facts {
		out[name] = value
	}
	return out
}

func WithTelemetry(ctx context.Context, t *Telemetry) context.Context {
	return context.WithValue(ctx, telemetryKey{}, t)
}

func record(ctx context.Context, name string, value any) {
	if t, ok := ctx.Value(telemetryKey{}).(*Telemetry); ok && t != nil {
		t.Set(name, value)
	}
}
