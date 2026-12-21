package workspace

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func pruneFixture(t *testing.T, w *Workspace, rel string, mod time.Time) string {
	t.Helper()
	path := filepath.Join(w.Root, rel)
	if err := os.MkdirAll(path, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPruneRemovesOldLeavesAndKeepsTheMirror(t *testing.T) {
	w, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-72 * time.Hour)
	recent := time.Now()

	oldCheckout := pruneFixture(t, w, "checkouts/repo1/deadbeef", old)
	liveCheckout := pruneFixture(t, w, "checkouts/repo1/cafebabe", recent)
	oldBinary := pruneFixture(t, w, "bin/repo1/sha1/deadbeef", old)
	liveBinary := pruneFixture(t, w, "bin/repo1/sha1/cafebabe", recent)
	mirror := pruneFixture(t, w, "mirror/repo1.git", old)

	result, err := w.Prune(context.Background(), 24*time.Hour, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Checkouts != 1 || result.Binaries != 1 {
		t.Errorf("pruned = %+v, want 1 checkout and 1 build dir", result)
	}
	for _, gone := range []string{oldCheckout, oldBinary} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("%s survived pruning", gone)
		}
	}
	for _, kept := range []string{liveCheckout, liveBinary, mirror} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s was removed: %v", kept, err)
		}
	}
}

func TestPruneDryRunChangesNothing(t *testing.T) {
	w, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-72 * time.Hour)
	path := pruneFixture(t, w, "checkouts/repo1/deadbeef", old)

	result, err := w.Prune(context.Background(), 24*time.Hour, true)
	if err != nil {
		t.Fatal(err)
	}
	if result.Checkouts != 1 {
		t.Errorf("dry run counted %d, want 1", result.Checkouts)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("dry run removed %s: %v", path, err)
	}
}

func TestPruneNeedsPositiveAge(t *testing.T) {
	w, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Prune(context.Background(), 0, false); err == nil {
		t.Error("prune accepted a zero age")
	}
}

func TestPruneWithoutDirectories(t *testing.T) {
	w, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	result, err := w.Prune(context.Background(), time.Hour, false)
	if err != nil || result.Checkouts != 0 || result.Binaries != 0 {
		t.Errorf("empty root = %+v, %v", result, err)
	}
}
