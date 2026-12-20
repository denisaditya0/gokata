package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var _ Store = (*FS)(nil)

func newFS(t *testing.T) *FS {
	t.Helper()
	f, err := NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestPutGetListRemove(t *testing.T) {
	f := newFS(t)
	ctx := context.Background()
	base := time.Now().UTC().Truncate(time.Second)

	for i, id := range []string{"run-b", "run-a"} {
		run := Run{
			ID: id, Project: "core", Repo: "https://host/suite", Ref: "main",
			SHA: "abc1234", Status: "passed",
			CreatedAt: base.Add(time.Duration(i) * time.Second),
			Labels:    map[string][]string{"stage": {"sit"}},
		}
		if err := f.Put(ctx, run); err != nil {
			t.Fatalf("Put %s: %v", id, err)
		}
	}

	got, err := f.Get(ctx, "run-a")
	if err != nil || got.SHA != "abc1234" || got.Status != "passed" {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	if got.Project != "core" || got.Repo != "https://host/suite" || got.Ref != "main" {
		t.Errorf("identity = %q/%q/%q, want core/https://host/suite/main", got.Project, got.Repo, got.Ref)
	}

	runs, err := f.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 || runs[0].ID != "run-b" || runs[1].ID != "run-a" {
		t.Errorf("List = %+v, want oldest first", runs)
	}

	if err := f.Remove(ctx, "run-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Get(ctx, "run-a"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get after Remove = %v, want ErrNotFound", err)
	}
}

func TestArtifacts(t *testing.T) {
	f := newFS(t)
	ctx := context.Background()
	if err := f.Put(ctx, Run{ID: "run-1"}); err != nil {
		t.Fatal(err)
	}
	if err := f.PutArtifact(ctx, "run-1", "events.jsonl", []byte("line\n")); err != nil {
		t.Fatal(err)
	}
	data, err := f.GetArtifact(ctx, "run-1", "events.jsonl")
	if err != nil || string(data) != "line\n" {
		t.Fatalf("GetArtifact = %q, %v", data, err)
	}
	if _, err := f.GetArtifact(ctx, "run-1", "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing artifact = %v", err)
	}
	for _, name := range []string{"../escape", "a/b", ".."} {
		if err := f.PutArtifact(ctx, "run-1", name, nil); err == nil {
			t.Errorf("artifact name %q must be rejected", name)
		}
	}
	if err := f.PutArtifact(ctx, "../escape", "ok", nil); err == nil {
		t.Error("run id ../escape must be rejected")
	}
	// No stray file outside the run directory.
	if _, err := os.Stat(filepath.Join(f.Root, "escape")); err == nil {
		t.Error("artifact escaped the run directory")
	}
}

func TestFSGetArtifactRejectsOversizedFile(t *testing.T) {
	f := newFS(t)
	ctx := context.Background()
	if err := f.Put(ctx, Run{ID: "run-1"}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(f.Root, "runs", "run-1", "artifacts")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "oversized")
	if err := os.WriteFile(path, nil, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, MaxArtifactBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err := f.GetArtifact(ctx, "run-1", "oversized"); err == nil || !strings.Contains(err.Error(), "max") {
		t.Fatalf("GetArtifact oversized = %v", err)
	}
}

func TestRetentionByCountAndAge(t *testing.T) {
	f := newFS(t)
	ctx := context.Background()
	now := time.Now().UTC()
	runs := []Run{
		{ID: "old-1", CreatedAt: now.Add(-10 * time.Hour)},
		{ID: "old-2", CreatedAt: now.Add(-9 * time.Hour)},
		{ID: "new-1", CreatedAt: now.Add(-time.Hour)},
		{ID: "new-2", CreatedAt: now},
	}
	for _, run := range runs {
		if err := f.Put(ctx, run); err != nil {
			t.Fatal(err)
		}
	}

	removed, err := f.Retain(ctx, Policy{MaxRuns: 2, MaxAge: 5 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if removed != 2 {
		t.Fatalf("removed = %d, want 2", removed)
	}
	kept, err := f.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) != 2 || kept[0].ID != "new-1" || kept[1].ID != "new-2" {
		t.Errorf("kept = %+v, want the two newest", kept)
	}
}

func TestListSkipsCorruptRun(t *testing.T) {
	f := newFS(t)
	ctx := context.Background()
	if err := f.Put(ctx, Run{ID: "good", Status: "passed"}); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(f.Root, "runs", "bad")
	if err := os.MkdirAll(bad, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "run.json"), []byte("{"), 0644); err != nil {
		t.Fatal(err)
	}

	runs, err := f.List(ctx)
	if err != nil || len(runs) != 1 || runs[0].ID != "good" {
		t.Fatalf("List = %+v, %v; want only the valid run", runs, err)
	}
}

func TestReservedNamesRejected(t *testing.T) {
	f := newFS(t)
	ctx := context.Background()
	if err := f.Put(ctx, Run{ID: "CON"}); err == nil {
		t.Error("reserved run id must be rejected")
	}
	if err := f.Put(ctx, Run{ID: "run-1"}); err != nil {
		t.Fatal(err)
	}
	if err := f.PutArtifact(ctx, "run-1", "NUL", nil); err == nil {
		t.Error("reserved artifact name must be rejected")
	}
}

func TestRetentionRejectsNegativePolicy(t *testing.T) {
	f := newFS(t)
	if _, err := f.Retain(context.Background(), Policy{MaxRuns: -1}); err == nil {
		t.Error("negative MaxRuns must be rejected")
	}
}

func TestPutUpdatesExistingRun(t *testing.T) {
	f := newFS(t)
	ctx := context.Background()
	if err := f.Put(ctx, Run{ID: "run-1", Status: "running"}); err != nil {
		t.Fatal(err)
	}
	if err := f.Put(ctx, Run{ID: "run-1", Status: "passed"}); err != nil {
		t.Fatal(err)
	}
	runs, err := f.List(ctx)
	if err != nil || len(runs) != 1 || runs[0].Status != "passed" {
		t.Fatalf("List = %+v, %v", runs, err)
	}
	entries, err := os.ReadDir(filepath.Join(f.Root, "runs", "run-1"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if len(e.Name()) >= 5 && e.Name()[:5] == ".tmp-" {
			t.Errorf("temp file left behind: %s", e.Name())
		}
	}
}
