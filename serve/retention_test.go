package serve

import (
	"context"
	"testing"
	"time"

	"github.com/denisaditya0/gokata/store"
)

func TestRunRetentionRepeatsOnInterval(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go RunRetention(ctx, st, store.Policy{MaxAge: time.Hour}, 25*time.Millisecond)

	now := time.Now().UTC()
	if err := st.Put(context.Background(), store.Run{ID: "run-late", Status: "passed", CreatedAt: now.Add(-2 * time.Hour), UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the ticker to remove a late old run", func() bool {
		_, err := st.Get(context.Background(), "run-late")
		return err != nil
	})
}

func TestRunRetentionAppliesPolicyImmediately(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, run := range []store.Run{
		{ID: "run-old", Status: "passed", CreatedAt: now.Add(-48 * time.Hour), UpdatedAt: now},
		{ID: "run-new", Status: "passed", CreatedAt: now, UpdatedAt: now},
	} {
		if err := st.Put(context.Background(), run); err != nil {
			t.Fatal(err)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go RunRetention(ctx, st, store.Policy{MaxAge: 24 * time.Hour}, time.Hour)

	waitFor(t, "the old run to be removed", func() bool {
		_, err := st.Get(context.Background(), "run-old")
		return err != nil
	})
	if _, err := st.Get(context.Background(), "run-new"); err != nil {
		t.Errorf("recent run removed: %v", err)
	}
}
