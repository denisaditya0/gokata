package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
)

// Workspace owns one git mirror, worktrees cut from it and a build cache.
type Workspace struct {
	Root string

	// Git's mirror and worktree registry are shared state; checkouts are
	// serialized so concurrent runs cannot race on init or add.
	mu      sync.Mutex
	buildMu sync.Mutex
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

var (
	shaPattern      = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
	credentialURL   = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/@\s]+)@`)
	credentialQuery = regexp.MustCompile(`(?i)([?&][a-z0-9_-]*(?:token|key|secret|password|passwd|api[_-]?key|apikey|credential)[a-z0-9_-]*=)[^&\s"']+`)
)

func shortHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:8])
}

// NormalizeRepo returns a repo URL without userinfo or a trailing .git, so it
// can be stored and compared. Local paths are returned unchanged.
func NormalizeRepo(value string) string {
	if strings.Contains(value, "://") {
		if parsed, err := url.Parse(value); err == nil {
			parsed.User = nil
			value = parsed.String()
		}
	}
	return strings.TrimSuffix(strings.TrimRight(value, "/"), ".git")
}

func (w *Workspace) bindRepo(value string) error {
	marker := filepath.Join(w.Root, "repo")
	want := shortHash(NormalizeRepo(value))
	data, err := os.ReadFile(marker)
	if os.IsNotExist(err) {
		if err := os.WriteFile(marker, []byte(want), 0644); err != nil {
			return fmt.Errorf("workspace: bind repo: %w", err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("workspace: bind repo: %w", err)
	}
	if strings.TrimSpace(string(data)) != want {
		return fmt.Errorf("workspace: root is bound to a different repository; use a new workspace directory")
	}
	return nil
}

// Checkout fetches url if needed, resolves ref to a full commit SHA and cuts a
// detached worktree at that SHA. An existing worktree is reused.
func (w *Workspace) Checkout(ctx context.Context, url, ref string) (string, string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if !shaPattern.MatchString(ref) {
		return "", "", fmt.Errorf("workspace: invalid sha %q", ref)
	}
	if err := w.bindRepo(url); err != nil {
		return "", "", err
	}
	mirror := filepath.Join(w.Root, "mirror.git")
	if _, err := os.Stat(mirror); os.IsNotExist(err) {
		if err := git(ctx, w.Root, "init", "--bare", mirror); err != nil {
			return "", "", fmt.Errorf("workspace: init mirror: %w", err)
		}
	}
	if err := git(ctx, w.Root, "-C", mirror, "cat-file", "-e", ref+"^{commit}"); err != nil {
		if err := git(ctx, w.Root, "-C", mirror, "fetch", "--quiet", url, "+refs/heads/*:refs/remotes/origin/*"); err != nil {
			return "", "", fmt.Errorf("workspace: fetch: %w", err)
		}
	}
	full, err := gitOut(ctx, w.Root, "-C", mirror, "rev-parse", ref+"^{commit}")
	if err != nil {
		return "", "", fmt.Errorf("workspace: resolve %s: %w", ref, err)
	}
	sha := strings.TrimSpace(full)
	if !shaPattern.MatchString(sha) || len(sha) != 40 {
		return "", "", fmt.Errorf("workspace: invalid resolved sha %q", sha)
	}

	path := filepath.Join(w.Root, "checkouts", sha)
	if _, err := os.Stat(path); err == nil {
		head, headErr := gitOut(ctx, path, "rev-parse", "HEAD")
		top, topErr := gitOut(ctx, path, "rev-parse", "--show-toplevel")
		if headErr == nil && topErr == nil &&
			strings.TrimSpace(head) == sha && filepath.Clean(strings.TrimSpace(top)) == filepath.Clean(path) {
			return path, sha, nil
		}
		if err := os.RemoveAll(path); err != nil {
			return "", "", fmt.Errorf("workspace: clear stale checkout %s: %w", sha, err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return "", "", fmt.Errorf("workspace: create checkouts: %w", err)
	}
	_ = git(ctx, w.Root, "-C", mirror, "worktree", "prune")
	if err := git(ctx, w.Root, "-C", mirror, "worktree", "add", "--detach", path, sha); err != nil {
		_ = os.RemoveAll(path)
		return "", "", fmt.Errorf("workspace: worktree %s: %w", sha, err)
	}
	return path, sha, nil
}

// Head returns the full commit at a local repo path.
func Head(ctx context.Context, repo string) (string, error) {
	out, err := gitOut(ctx, repo, "rev-parse", "HEAD")
	if err != nil {
		return "", fmt.Errorf("workspace: HEAD: %w", err)
	}
	return strings.TrimSpace(out), nil
}

// Binary compiles the suite package in checkout once per SHA and package.
func (w *Workspace) Binary(ctx context.Context, checkout, sha, pkg string) (string, error) {
	if !shaPattern.MatchString(sha) || len(sha) != 40 {
		return "", fmt.Errorf("workspace: invalid sha %q", sha)
	}
	return w.build(ctx, checkout, sha, pkg)
}

const (
	maxSourceFile  = 4 << 20
	maxSourceTotal = 64 << 20
)

// SourceKey hashes HEAD plus tracked and untracked-but-not-ignored regular
// files. git lists the paths, so symlinks, .gitignore entries and special files
// never become hash inputs, and totals are bounded.
func (w *Workspace) SourceKey(ctx context.Context, checkout string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	head, err := gitOut(ctx, checkout, "rev-parse", "HEAD")
	if err != nil {
		return "", fmt.Errorf("workspace: source HEAD: %w", err)
	}
	raw, err := gitOut(ctx, checkout, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return "", fmt.Errorf("workspace: source files: %w", err)
	}
	hash := sha256.New()
	_, _ = hash.Write([]byte(strings.TrimSpace(head)))
	total := int64(0)
	for _, rel := range strings.Split(raw, "\x00") {
		if rel == "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		path := filepath.Join(checkout, filepath.FromSlash(rel))
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			// A tracked file deleted in the working tree must change the key.
			_, _ = hash.Write([]byte(rel))
			_, _ = hash.Write([]byte{0, 'D', 0})
			continue
		}
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxSourceFile {
			continue
		}
		if total+info.Size() > maxSourceTotal {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		_, _ = hash.Write([]byte(rel))
		_, _ = hash.Write([]byte{0})
		_, _ = hash.Write(data)
		_, _ = hash.Write([]byte{0})
		total += info.Size()
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// Dirty reports whether the checkout has uncommitted changes.
func (w *Workspace) Dirty(ctx context.Context, checkout string) (bool, error) {
	changes, err := gitOut(ctx, checkout, "status", "--porcelain")
	if err != nil {
		return false, fmt.Errorf("workspace: status: %w", err)
	}
	return strings.TrimSpace(changes) != "", nil
}

// DevBinary compiles a dirty checkout under a content-derived cache key.
func (w *Workspace) DevBinary(ctx context.Context, checkout, pkg string) (string, error) {
	key, err := w.SourceKey(ctx, checkout)
	if err != nil {
		return "", err
	}
	return w.build(ctx, checkout, "dev-"+shortHash(key), pkg)
}

func (w *Workspace) build(ctx context.Context, checkout, cacheID, pkg string) (string, error) {
	cacheKey := pkg + "|" + runtime.Version() + "|" + runtime.GOOS + "/" + runtime.GOARCH
	dir := filepath.Join(w.Root, "bin", cacheID, shortHash(cacheKey))
	bin := filepath.Join(dir, "suite")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	w.buildMu.Lock()
	defer w.buildMu.Unlock()
	if _, err := os.Stat(bin); err == nil {
		return bin, nil
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("workspace: create bin: %w", err)
	}
	tmpFile, err := os.CreateTemp(dir, "suite-*.tmp")
	if err != nil {
		return "", fmt.Errorf("workspace: build temp %s: %w", cacheID, err)
	}
	tmp := tmpFile.Name()
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("workspace: build temp %s: %w", cacheID, err)
	}
	cmd := exec.CommandContext(ctx, "go", "test", "-c", "-o", tmp, pkg)
	cmd.Dir = checkout
	cmd.Env = withoutAuthEnv(os.Environ())
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("workspace: build %s: %w: %s", cacheID, err, redactSecrets(string(out)))
	}
	if err := os.Rename(tmp, bin); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("workspace: cache binary %s: %w", cacheID, err)
	}
	return bin, nil
}

func withoutAuthEnv(env []string) []string {
	out := []string{}
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		if strings.EqualFold(name, "GOKATA_AUTH_USER") ||
			strings.EqualFold(name, "GOKATA_AUTH_PASSWORD") ||
			strings.EqualFold(name, "GOKATA_AUTH_PASSWORD_FILE") {
			continue
		}
		out = append(out, entry)
	}
	return out
}

func git(ctx context.Context, dir string, args ...string) error {
	_, err := gitOut(ctx, dir, args...)
	return err
}

func gitOut(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(withoutAuthEnv(os.Environ()),
		"GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "SSH_ASKPASS=")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %v: %w: %s", redactArgs(args), err, redactSecrets(string(out)))
	}
	return string(out), nil
}

func redactArgs(args []string) []string {
	out := make([]string, len(args))
	for i, arg := range args {
		if parsed, err := url.Parse(arg); err == nil && parsed.User != nil {
			out[i] = parsed.Scheme + "://***@" + parsed.Host + parsed.Path
			continue
		}
		out[i] = redactSecrets(arg)
	}
	return out
}

func redactSecrets(text string) string {
	return credentialQuery.ReplaceAllString(credentialURL.ReplaceAllString(text, "${1}***@"), "${1}***")
}
