package serve

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRunClockFiresWithCause(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	clock := newRunClock(cancel, 30*time.Millisecond, 0)
	defer clock.stop()

	select {
	case <-ctx.Done():
		if !errors.Is(context.Cause(ctx), errRunTimeout) {
			t.Errorf("cause = %v", context.Cause(ctx))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the clock never fired")
	}
}

func TestRunClockSetExtendsAndCaps(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	clock := newRunClock(cancel, 50*time.Millisecond, 10*time.Minute)
	defer clock.stop()

	if _, err := clock.set(5 * time.Minute); err != nil {
		t.Fatalf("set: %v", err)
	}
	select {
	case <-ctx.Done():
		t.Fatal("extended clock fired early")
	case <-time.After(200 * time.Millisecond):
	}
	if _, err := clock.set(time.Millisecond); err == nil {
		t.Error("a deadline in the past was accepted")
	}
	if _, err := clock.set(11 * time.Minute); err == nil {
		t.Error("a deadline above the maximum was accepted")
	}

	limit, remaining := clock.current()
	if limit != 5*time.Minute || remaining <= 0 || remaining > limit {
		t.Errorf("current = %s/%s", limit, remaining)
	}
}
