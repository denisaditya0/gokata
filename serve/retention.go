package serve

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/denisaditya0/gokata/store"
)

// RunRetention applies policy once and then on every interval until ctx ends.
func RunRetention(ctx context.Context, st store.Store, policy store.Policy, interval time.Duration) {
	if interval <= 0 {
		interval = time.Hour
	}
	retain := func() {
		removed, err := st.Retain(ctx, policy)
		if err != nil {
			fmt.Fprintf(os.Stderr, "serve: retention: %v\n", err)
			return
		}
		if removed > 0 {
			fmt.Fprintf(os.Stderr, "gokata: retention removed %d run(s)\n", removed)
		}
	}
	retain()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			retain()
		}
	}
}
