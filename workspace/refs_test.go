package workspace

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseRef(t *testing.T) {
	valid := map[string]string{
		"main":                  "main",
		"release/1.2":           "release/1.2",
		"feat/PAY-42":           "feat/PAY-42",
		"refs/heads/main":       "main",
		"origin/main":           "main",
		"abcdef1":               "abcdef1",
		strings.Repeat("a", 40): strings.Repeat("a", 40),
	}
	for in, want := range valid {
		got, err := ParseRef(in)
		if err != nil || got != want {
			t.Errorf("ParseRef(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	invalid := []string{
		"", " ", "-main", "a..b", "a b", "a?b", "a[b", "x.lock", "HEAD",
		"a@{1}", "a//b", ".hidden", "a/", "refs/heads/", "origin/",
		strings.Repeat("a", 256),
	}
	for _, in := range invalid {
		if got, err := ParseRef(in); err == nil {
			t.Errorf("ParseRef(%q) = %q, want an error", in, got)
		}
	}
	if _, err := ParseBranch("abcdef1"); err == nil {
		t.Error("ParseBranch accepted a commit")
	}
	if got, err := ParseBranch("develop"); err != nil || got != "develop" {
		t.Errorf("ParseBranch(develop) = %q, %v", got, err)
	}
}

func TestCheckoutTracksBranchTip(t *testing.T) {
	repo, _ := fixture(t)
	branch := gitFixtureOut(t, repo, "rev-parse", "--abbrev-ref", "HEAD")
	w, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	first, firstSHA, err := w.Checkout(ctx, repo, branch, Auth{})
	if err != nil {
		t.Fatalf("Checkout: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repo, "second.txt"), []byte("second"), 0644); err != nil {
		t.Fatal(err)
	}
	gitFixtureOut(t, repo, "add", "-A")
	gitFixtureOut(t, repo, "commit", "-q", "-m", "second")
	want := gitFixtureOut(t, repo, "rev-parse", branch)

	second, secondSHA, err := w.Checkout(ctx, repo, branch, Auth{})
	if err != nil {
		t.Fatalf("Checkout after advance: %v", err)
	}
	if secondSHA != want {
		t.Errorf("branch sha = %q, want %q", secondSHA, want)
	}
	if secondSHA == firstSHA || second == first {
		t.Error("branch checkout reused the stale tip")
	}

	cached, cachedSHA, err := w.Checkout(ctx, repo, firstSHA, Auth{})
	if err != nil || cachedSHA != firstSHA || cached != first {
		t.Errorf("old commit checkout = %q/%q, %v", cached, cachedSHA, err)
	}
}

func TestCheckoutResolvesTag(t *testing.T) {
	repo, sha := fixture(t)
	gitFixtureOut(t, repo, "tag", "-a", "v1", "-m", "v1")
	w, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, got, err := w.Checkout(context.Background(), repo, "v1", Auth{}); err != nil || got != sha {
		t.Errorf("tag checkout = %q, %v; want %q", got, err, sha)
	}
}

func TestRefsListsBranchesAndTags(t *testing.T) {
	repo, _ := fixture(t)
	defaultBranch := gitFixtureOut(t, repo, "rev-parse", "--abbrev-ref", "HEAD")
	gitFixtureOut(t, repo, "branch", "feat/x")
	gitFixtureOut(t, repo, "tag", "v1")

	w, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	refs, err := w.Refs(ctx, repo, Auth{}, defaultBranch, false)
	if err != nil {
		t.Fatal(err)
	}
	if refs.Default != defaultBranch {
		t.Errorf("default = %q, want %q", refs.Default, defaultBranch)
	}
	if !contains(refs.Branches, defaultBranch) || !contains(refs.Branches, "feat/x") {
		t.Errorf("branches = %v", refs.Branches)
	}
	if !contains(refs.Tags, "v1") {
		t.Errorf("tags = %v", refs.Tags)
	}

	gitFixtureOut(t, repo, "branch", "feat/late")
	cached, err := w.Refs(ctx, repo, Auth{}, defaultBranch, false)
	if err != nil {
		t.Fatal(err)
	}
	if contains(cached.Branches, "feat/late") {
		t.Error("a cached listing fetched without refresh")
	}
	refreshed, err := w.Refs(ctx, repo, Auth{}, defaultBranch, true)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(refreshed.Branches, "feat/late") {
		t.Errorf("refresh missed a new branch: %v", refreshed.Branches)
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
