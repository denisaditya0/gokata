package workspace

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
)

// Workspace owns a git mirror, the worktrees cut from it and the build cache.
type Workspace struct {
	Root string

	// Git's mirror and worktree registry are shared state; checkouts are
	// serialized so concurrent runs cannot race on init or add.
	mu sync.Mutex
}

func New(root string) (*Workspace, error) {
	if root == "" {
		return nil, fmt.Errorf("workspace: empty root")
	}
	if err := os.MkdirAll(root, 0755); err != nil {
		return nil, fmt.Errorf("workspace: create root: %w", err)
	}
	return &Workspace{Root: root}, nil
}

var shaPattern = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// Checkout fetches url into the mirror and cuts a detached worktree at sha.
// An existing worktree for that SHA is reused.
func (w *Workspace) Checkout(ctx context.Context, url, sha string) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if !shaPattern.MatchString(sha) {
		return "", fmt.Errorf("workspace: invalid sha %q", sha)
	}
	mirror := filepath.Join(w.Root, "mirror.git")
	if _, err := os.Stat(mirror); os.IsNotExist(err) {
		if err := git(ctx, w.Root, "init", "--bare", mirror); err != nil {
			return "", fmt.Errorf("workspace: init mirror: %w", err)
		}
	}
	if err := git(ctx, w.Root, "-C", mirror, "fetch", "--quiet", url, "+refs/heads/*:refs/remotes/origin/*"); err != nil {
		return "", fmt.Errorf("workspace: fetch %s: %w", url, err)
	}
	if err := git(ctx, w.Root, "-C", mirror, "cat-file", "-e", sha+"^{commit}"); err != nil {
		return "", fmt.Errorf("workspace: sha %s not fetched: %w", sha, err)
	}

	path := filepath.Join(w.Root, "checkouts", sha)
	if _, err := os.Stat(path); err == nil {
		inside, err := gitOut(ctx, path, "rev-parse", "--is-inside-work-tree")
		if err == nil && strings.TrimSpace(inside) == "true" {
			return path, nil
		}
		// An interrupted add can leave a directory without registering it.
		if err := os.RemoveAll(path); err != nil {
			return "", fmt.Errorf("workspace: clear stale checkout %s: %w", sha, err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return "", fmt.Errorf("workspace: create checkouts: %w", err)
	}
	// Drop registration entries left behind by an interrupted add.
	_ = git(ctx, w.Root, "-C", mirror, "worktree", "prune")
	if err := git(ctx, w.Root, "-C", mirror, "worktree", "add", "--detach", path, sha); err != nil {
		_ = os.RemoveAll(path)
		return "", fmt.Errorf("workspace: worktree %s: %w", sha, err)
	}
	return path, nil
}

// Binary compiles the suite package in checkout once per SHA. Later calls
// return the cached path without invoking the compiler.
func (w *Workspace) Binary(ctx context.Context, checkout, sha, pkg string) (string, error) {
	if !shaPattern.MatchString(sha) {
		return "", fmt.Errorf("workspace: invalid sha %q", sha)
	}
	bin := filepath.Join(w.Root, "bin", sha, "suite")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if _, err := os.Stat(bin); err == nil {
		return bin, nil
	}
	if err := os.MkdirAll(filepath.Dir(bin), 0755); err != nil {
		return "", fmt.Errorf("workspace: create bin: %w", err)
	}
	cmd := exec.CommandContext(ctx, "go", "test", "-c", "-o", bin, pkg)
	cmd.Dir = checkout
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("workspace: build %s: %w: %s", sha, err, out)
	}
	return bin, nil
}

func git(ctx context.Context, dir string, args ...string) error {
	_, err := gitOut(ctx, dir, args...)
	return err
}

func gitOut(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %v: %w: %s", args, err, out)
	}
	return string(out), nil
}
