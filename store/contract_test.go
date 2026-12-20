package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

// runStoreContract pins the behaviour shared by filesystem and SQLite stores.
func runStoreContract(t *testing.T, newStore func(*testing.T) Store) {
	t.Helper()
	ctx := context.Background()
	s := newStore(t)
	if closer, ok := s.(interface{ Close() error }); ok {
		defer closer.Close()
	}

	older := Run{ID: "run-a", Project: "core", Repo: "https://host/suite", Ref: "main", Seed: 99, Status: "passed", CreatedAt: time.Now().Add(-time.Hour), Labels: map[string][]string{"stage": {"sit"}}}
	newer := Run{ID: "run-b", Status: "failed", CreatedAt: time.Now()}
	for _, run := range []Run{newer, older} {
		if err := s.Put(ctx, run); err != nil {
			t.Fatalf("Put(%s): %v", run.ID, err)
		}
	}
	got, err := s.Get(ctx, "run-a")
	if err != nil || got.Status != "passed" || got.Seed != 99 || got.Labels["stage"][0] != "sit" {
		t.Fatalf("Get(run-a) = %+v, %v", got, err)
	}
	if got.Project != "core" || got.Repo != "https://host/suite" || got.Ref != "main" {
		t.Errorf("identity = %q/%q/%q", got.Project, got.Repo, got.Ref)
	}
	runs, err := s.List(ctx)
	if err != nil || len(runs) != 2 || runs[0].ID != "run-a" || runs[1].ID != "run-b" {
		t.Fatalf("List = %+v, %v (want oldest first)", runs, err)
	}
	updated := older
	updated.Status = "cancelled"
	if err := s.Put(ctx, updated); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Get(ctx, "run-a")
	if got.Status != "cancelled" || got.Seed != 99 || !got.CreatedAt.Equal(older.CreatedAt) {
		t.Errorf("re-Put did not replace the record: %+v", got)
	}

	if err := s.PutArtifact(ctx, "run-a", "ginkgo.json", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	data, err := s.GetArtifact(ctx, "run-a", "ginkgo.json")
	if err != nil || string(data) != "{}" {
		t.Fatalf("GetArtifact = %q, %v", data, err)
	}
	if _, err := s.GetArtifact(ctx, "run-a", "absent.json"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("missing artifact: %v", err)
	}
	oversized := make([]byte, MaxArtifactBytes+1)
	if err := s.PutArtifact(ctx, "run-a", "too-big", oversized); err == nil || !strings.Contains(err.Error(), "max") {
		t.Errorf("oversized artifact accepted: %v", err)
	}
	if data, err := s.GetArtifact(ctx, "run-a", "ginkgo.json"); err != nil || string(data) != "{}" {
		t.Errorf("artifact changed after oversized rejection: %q, %v", data, err)
	}
	if _, err := s.Get(ctx, "absent"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("missing run: %v", err)
	}
	if err := s.PutArtifact(ctx, "run-b", "../escape", []byte("x")); err == nil {
		t.Error("traversal artifact name accepted")
	}
	if err := s.PutArtifact(ctx, "run-b", "trailing.", []byte("x")); err == nil {
		t.Error("trailing-dot artifact name accepted")
	}
	if err := s.Put(ctx, Run{ID: "../escape"}); err == nil {
		t.Error("traversal run id accepted")
	}

	if removed, err := s.Retain(ctx, Policy{MaxRuns: 1}); err != nil || removed != 1 {
		t.Fatalf("Retain = %d, %v", removed, err)
	}
	runs, _ = s.List(ctx)
	if len(runs) != 1 || runs[0].ID != "run-b" {
		t.Errorf("after Retain: %+v", runs)
	}
	if err := s.Remove(ctx, "run-b"); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(ctx, "run-b"); err != nil {
		t.Errorf("Remove must be idempotent: %v", err)
	}
	if _, err := s.Retain(ctx, Policy{MaxRuns: -1}); err == nil {
		t.Error("negative policy accepted")
	}
}
