package workspace

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCheckoutReuseBumpsMtimeAndSurvivesPrune(t *testing.T) {
	repo, sha := fixture(t)
	w, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	path, _, err := w.Checkout(ctx, repo, sha, Auth{})
	if err != nil {
		t.Fatal(err)
	}

	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.Checkout(ctx, repo, sha, Auth{}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().After(old.Add(time.Hour)) {
		t.Errorf("reuse did not bump mtime: %v", info.ModTime())
	}

	if _, err := w.Prune(ctx, time.Minute, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("prune removed a recently reused checkout: %v", err)
	}
}

func TestBuildCacheHitBumpsMtimeAndSurvivesPrune(t *testing.T) {
	repo, sha := fixture(t)
	w, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	checkout, _, err := w.Checkout(ctx, repo, sha, Auth{})
	if err != nil {
		t.Fatal(err)
	}
	bin, err := w.Binary(ctx, repo, checkout, sha, ".")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(bin)
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Binary(ctx, repo, checkout, sha, "."); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().After(old.Add(time.Hour)) {
		t.Errorf("cache hit did not bump mtime: %v", info.ModTime())
	}

	if _, err := w.Prune(ctx, time.Minute, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Errorf("prune removed a recently used build: %v", err)
	}
}
