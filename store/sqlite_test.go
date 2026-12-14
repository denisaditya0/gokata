package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestFSContract(t *testing.T) {
	runStoreContract(t, func(t *testing.T) Store {
		fs, err := NewFS(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		return fs
	})
}

func TestSQLiteContract(t *testing.T) {
	runStoreContract(t, func(t *testing.T) Store {
		db, err := NewSQLite(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		return db
	})
}

func TestSQLiteReopensFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runs.db")
	first, err := NewSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := first.Put(ctx, Run{ID: "run-1", Status: "passed"}); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := NewSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	run, err := second.Get(ctx, "run-1")
	if err != nil || run.Status != "passed" {
		t.Fatalf("reopened run = %+v, %v", run, err)
	}
}

func TestSQLiteRetainRemovesArtifacts(t *testing.T) {
	db, err := NewSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	now := time.Now().UTC()
	if err := db.Put(ctx, Run{ID: "run-1", Status: "passed", CreatedAt: now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := db.Put(ctx, Run{ID: "run-2", Status: "passed", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.PutArtifact(ctx, "run-1", "ginkgo.json", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	removed, err := db.Retain(ctx, Policy{MaxRuns: 1})
	if err != nil || removed != 1 {
		t.Fatalf("Retain = %d, %v", removed, err)
	}
	if _, err := db.GetArtifact(ctx, "run-1", "ginkgo.json"); err == nil {
		t.Error("artifact survived removal of its run")
	}
}
