package workspace

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func gitFixtureOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func fixture(t *testing.T) (string, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dir := t.TempDir()
	gitFixtureOut(t, dir, "init", "-q")
	gitFixtureOut(t, dir, "config", "user.email", "test@example.com")
	gitFixtureOut(t, dir, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/suite\n\ngo 1.26\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "suite_test.go"), []byte("package suite\nimport \"testing\"\nfunc TestSuite(t *testing.T) {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	gitFixtureOut(t, dir, "add", "-A")
	gitFixtureOut(t, dir, "commit", "-q", "-m", "init")
	return dir, gitFixtureOut(t, dir, "rev-parse", "HEAD")
}

func TestCheckoutIsCachedAndValidatesSHA(t *testing.T) {
	repo, sha := fixture(t)
	w, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	path, err := w.Checkout(context.Background(), repo, sha)
	if err != nil {
		t.Fatalf("Checkout: %v", err)
	}
	if _, err := os.Stat(filepath.Join(path, "go.mod")); err != nil {
		t.Errorf("checkout missing go.mod: %v", err)
	}
	again, err := w.Checkout(context.Background(), repo, sha)
	if err != nil || again != path {
		t.Errorf("cached checkout = %q, %v; want %q", again, err, path)
	}
	if _, err := w.Checkout(context.Background(), repo, "not-a-sha"); err == nil {
		t.Error("invalid sha must be rejected")
	}
}

func TestConcurrentCheckoutSameSHA(t *testing.T) {
	repo, sha := fixture(t)
	w, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	paths := make([]string, 4)
	errs := make([]error, 4)
	var wg sync.WaitGroup
	for i := range paths {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			paths[i], errs[i] = w.Checkout(context.Background(), repo, sha)
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("checkout %d: %v", i, err)
		}
		if paths[i] != paths[0] {
			t.Errorf("checkout %d = %q, want %q", i, paths[i], paths[0])
		}
	}
}

func TestBinaryBuildsOncePerSHA(t *testing.T) {
	repo, sha := fixture(t)
	w, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	checkout, err := w.Checkout(context.Background(), repo, sha)
	if err != nil {
		t.Fatal(err)
	}

	bin, err := w.Binary(context.Background(), checkout, sha, "./...")
	if err != nil {
		t.Fatalf("Binary: %v", err)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("binary missing: %v", err)
	}

	// Break the source: a cached build must still succeed.
	if err := os.Remove(filepath.Join(checkout, "go.mod")); err != nil {
		t.Fatal(err)
	}
	cached, err := w.Binary(context.Background(), checkout, sha, "./...")
	if err != nil || cached != bin {
		t.Errorf("cached binary = %q, %v; want %q", cached, err, bin)
	}
}

func TestNewRejectsEmptyRoot(t *testing.T) {
	if _, err := New(""); err == nil {
		t.Error("empty root must be rejected")
	}
}
