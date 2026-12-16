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

	path, full, err := w.Checkout(context.Background(), repo, sha)
	if err != nil {
		t.Fatalf("Checkout: %v", err)
	}
	if full != strings.TrimSpace(sha) {
		t.Errorf("full sha = %q, want %q", full, sha)
	}
	if _, err := os.Stat(filepath.Join(path, "go.mod")); err != nil {
		t.Errorf("checkout missing go.mod: %v", err)
	}
	again, same, err := w.Checkout(context.Background(), repo, sha)
	if err != nil || again != path || same != full {
		t.Errorf("cached checkout = %q/%q, %v; want %q", again, same, err, path)
	}
	if _, _, err := w.Checkout(context.Background(), repo, "not-a-sha"); err == nil {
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
			paths[i], _, errs[i] = w.Checkout(context.Background(), repo, sha)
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
	checkout, full, err := w.Checkout(context.Background(), repo, sha)
	if err != nil {
		t.Fatal(err)
	}

	bin, err := w.Binary(context.Background(), checkout, full, "./...")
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
	cached, err := w.Binary(context.Background(), checkout, full, "./...")
	if err != nil || cached != bin {
		t.Errorf("cached binary = %q, %v; want %q", cached, err, bin)
	}
}

func TestSourceKeyChangesWhenTrackedFileDeleted(t *testing.T) {
	repo, sha := fixture(t)
	w, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	checkout, _, err := w.Checkout(context.Background(), repo, sha)
	if err != nil {
		t.Fatal(err)
	}
	first, err := w.SourceKey(context.Background(), checkout)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(checkout, "go.mod")); err != nil {
		t.Fatal(err)
	}
	second, err := w.SourceKey(context.Background(), checkout)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Error("deleting a tracked file did not change the source key")
	}
}

func TestDevBinaryCachesBySourceKey(t *testing.T) {
	repo, sha := fixture(t)
	w, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	checkout, _, err := w.Checkout(context.Background(), repo, sha)
	if err != nil {
		t.Fatal(err)
	}
	first, err := w.DevBinary(context.Background(), checkout, "./...")
	if err != nil {
		t.Fatal(err)
	}
	again, err := w.DevBinary(context.Background(), checkout, "./...")
	if err != nil {
		t.Fatal(err)
	}
	if first != again {
		t.Errorf("unchanged source rebuilt: %s -> %s", first, again)
	}
	if err := os.WriteFile(filepath.Join(checkout, "dev-note.txt"), []byte("edit"), 0644); err != nil {
		t.Fatal(err)
	}
	changed, err := w.DevBinary(context.Background(), checkout, "./...")
	if err != nil {
		t.Fatal(err)
	}
	if changed == first {
		t.Error("edited source reused the old binary")
	}
}

func TestDevSourceKeyChangesWithEdit(t *testing.T) {
	repo, sha := fixture(t)
	w, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	checkout, _, err := w.Checkout(context.Background(), repo, sha)
	if err != nil {
		t.Fatal(err)
	}
	first, err := w.SourceKey(context.Background(), checkout)
	if err != nil {
		t.Fatal(err)
	}
	dirty, err := w.Dirty(context.Background(), checkout)
	if err != nil || dirty {
		t.Fatalf("clean checkout dirty = %v, %v", dirty, err)
	}
	if err := os.WriteFile(filepath.Join(checkout, "dev-note.txt"), []byte("edit"), 0644); err != nil {
		t.Fatal(err)
	}
	second, err := w.SourceKey(context.Background(), checkout)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Error("source key did not change after an uncommitted edit")
	}
	dirty, err = w.Dirty(context.Background(), checkout)
	if err != nil || !dirty {
		t.Errorf("dirty checkout = %v, %v", dirty, err)
	}
}

func TestRedactEmbeddedCredentials(t *testing.T) {
	in := "fatal: unable to access 'https://user:supersecret@host/repo/': failed"
	got := redactSecrets(in)
	if strings.Contains(got, "supersecret") || !strings.Contains(got, "***@host") {
		t.Errorf("redacted = %q", got)
	}
	for _, input := range []string{
		"fatal: unable to access 'https://ghp_supersecret@host/repo.git': denied",
		"fatal: unable to access 'https://host/repo?token=supersecret': denied",
	} {
		if masked := redactSecrets(input); strings.Contains(masked, "supersecret") {
			t.Errorf("redacted = %q", masked)
		}
	}
	args := redactArgs([]string{"fetch", "https://user:supersecret@host/repo"})
	if strings.Contains(strings.Join(args, " "), "supersecret") {
		t.Errorf("args = %v", args)
	}
}

func TestRepoBindingAndShortRef(t *testing.T) {
	repo, sha := fixture(t)
	w, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, full, err := w.Checkout(context.Background(), repo, sha[:12])
	if err != nil {
		t.Fatal(err)
	}
	if full != strings.TrimSpace(sha) {
		t.Errorf("full = %q, want %q", full, sha)
	}
	other, _ := fixture(t)
	if _, _, err := w.Checkout(context.Background(), other, sha); err == nil {
		t.Error("workspace must reject a second repository")
	}
}

func TestBuildEnvScrubsAuthCaseInsensitively(t *testing.T) {
	env := withoutAuthEnv([]string{"PATH=/bin", "GOKATA_AUTH_PASSWORD=secret", "gokata_auth_user=alice"})
	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "secret") || strings.Contains(joined, "alice") {
		t.Errorf("env = %v", env)
	}
}

func TestNewRejectsEmptyRoot(t *testing.T) {
	if _, err := New(""); err == nil {
		t.Error("empty root must be rejected")
	}
}
