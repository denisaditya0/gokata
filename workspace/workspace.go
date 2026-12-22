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
	"time"

	"github.com/denisaditya0/gokata/secrets"
)

// Workspace owns one git mirror per repository, worktrees cut from it and a
// build cache.
type Workspace struct {
	Root string

	// Git's mirror and worktree registry are shared state per repository, and
	// builds share one cache directory per key; both are serialized by key so
	// unrelated repositories and packages never wait on each other.
	repos  keyedMutex
	builds keyedMutex
}

type keyedMutex struct {
	mu sync.Mutex
	m  map[string]*sync.Mutex
}

func (k *keyedMutex) get(key string) *sync.Mutex {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.m == nil {
		k.m = map[string]*sync.Mutex{}
	}
	m := k.m[key]
	if m == nil {
		m = &sync.Mutex{}
		k.m[key] = m
	}
	return m
}

func (w *Workspace) repoID(url string) string {
	return shortHash(NormalizeRepo(url))
}

func (w *Workspace) mirror(repoID string) string {
	return filepath.Join(w.Root, "mirror", repoID+".git")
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

// credentialWords matches query parameter names that carry secrets.
const credentialWords = `token|key|secret|password|passwd|credential`

var (
	shaPattern      = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
	credentialURL   = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^/@\s]+)@`)
	credentialQuery = regexp.MustCompile(`(?i)([?&][a-z0-9_-]*(?:` + credentialWords + `)[a-z0-9_-]*=)[^&\s"']+`)
	credentialParam = regexp.MustCompile(`(?i)(?:` + credentialWords + `)`)
)

func shortHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:8])
}

// NormalizeRepo returns a repo URL without userinfo, credential query
// parameters or a trailing .git, so it can be stored and compared. Local paths
// are returned unchanged.
func NormalizeRepo(value string) string {
	if strings.Contains(value, "://") {
		if parsed, err := url.Parse(value); err == nil {
			parsed.User = nil
			query := parsed.Query()
			for name := range query {
				if credentialParam.MatchString(name) {
					query.Del(name)
				}
			}
			parsed.RawQuery = query.Encode()
			value = parsed.String()
		}
	}
	return strings.TrimSuffix(strings.TrimRight(value, "/"), ".git")
}

// Checkout fetches url if needed, resolves ref to a full commit SHA and cuts a
// detached worktree at that SHA. An existing worktree is reused. Each
// repository gets its own mirror and checkout tree, so one workspace root can
// serve several repositories.
func (w *Workspace) Checkout(ctx context.Context, url, ref string, auth Auth) (string, string, error) {
	name, err := ParseRef(ref)
	if err != nil {
		return "", "", err
	}
	isCommit := shaPattern.MatchString(name)
	id := w.repoID(url)
	mu := w.repos.get(id)
	mu.Lock()
	defer mu.Unlock()

	mirror := w.mirror(id)
	if _, err := os.Stat(mirror); os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(mirror), 0755); err != nil {
			return "", "", fmt.Errorf("workspace: create mirror dir: %w", err)
		}
		if err := git(ctx, w.Root, "init", "--bare", mirror); err != nil {
			return "", "", fmt.Errorf("workspace: init mirror: %w", err)
		}
	}
	// A commit only needs the object; a branch or tag must be the current tip.
	needFetch := !isCommit
	if isCommit {
		needFetch = git(ctx, w.Root, "-C", mirror, "cat-file", "-e", name+"^{commit}") != nil
	}
	if needFetch {
		fetchStart := time.Now()
		if err := w.fetch(ctx, mirror, url, auth); err != nil {
			return "", "", err
		}
		record(ctx, "fetch_ms", time.Since(fetchStart).Milliseconds())
	}
	sha, err := w.resolveRef(ctx, mirror, name, isCommit)
	if err != nil {
		return "", "", err
	}

	path := filepath.Join(w.Root, "checkouts", id, sha)
	if _, err := os.Stat(path); err == nil {
		head, headErr := gitOut(ctx, path, "rev-parse", "HEAD")
		top, topErr := gitOut(ctx, path, "rev-parse", "--show-toplevel")
		if headErr == nil && topErr == nil &&
			strings.TrimSpace(head) == sha && filepath.Clean(strings.TrimSpace(top)) == filepath.Clean(path) {
			// Prune is idle-only; a reuse must look active so it cannot remove
			// a checkout a live run is about to read.
			bumpActivity(path)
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
	worktreeStart := time.Now()
	if err := git(ctx, w.Root, "-C", mirror, "worktree", "add", "--detach", path, sha); err != nil {
		_ = os.RemoveAll(path)
		return "", "", fmt.Errorf("workspace: worktree %s: %w", sha, err)
	}
	record(ctx, "worktree_ms", time.Since(worktreeStart).Milliseconds())
	return path, sha, nil
}

// bumpActivity marks a cached checkout or build directory as used. Prune is
// idle-only, but a reuse must not look older than the run that just started.
func bumpActivity(path string) {
	now := time.Now()
	_ = os.Chtimes(path, now, now)
}

// Head returns the full commit at a local repo path.
func Head(ctx context.Context, repo string) (string, error) {
	out, err := gitOut(ctx, repo, "rev-parse", "HEAD")
	if err != nil {
		return "", fmt.Errorf("workspace: HEAD: %w", err)
	}
	return strings.TrimSpace(out), nil
}

// Binary compiles the suite package in a repository checkout once per SHA and
// package.
func (w *Workspace) Binary(ctx context.Context, repo, checkout, sha, pkg string) (string, error) {
	if !shaPattern.MatchString(sha) || len(sha) != 40 {
		return "", fmt.Errorf("workspace: invalid sha %q", sha)
	}
	return w.build(ctx, repo, checkout, sha, pkg)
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
func (w *Workspace) DevBinary(ctx context.Context, repo, checkout, pkg string) (string, error) {
	key, err := w.SourceKey(ctx, checkout)
	if err != nil {
		return "", err
	}
	return w.build(ctx, repo, checkout, "dev-"+shortHash(key), pkg)
}

func (w *Workspace) build(ctx context.Context, repo, checkout, cacheID, pkg string) (string, error) {
	id := w.repoID(repo)
	cacheKey := id + "|" + pkg + "|" + runtime.Version() + "|" + runtime.GOOS + "/" + runtime.GOARCH
	dir := filepath.Join(w.Root, "bin", id, cacheID, shortHash(cacheKey))
	bin := filepath.Join(dir, "suite")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	mu := w.builds.get(cacheKey)
	mu.Lock()
	defer mu.Unlock()
	if _, err := os.Stat(bin); err == nil {
		record(ctx, "build_cache_hit", true)
		bumpActivity(dir)
		return bin, nil
	}
	record(ctx, "build_cache_hit", false)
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

// Tool builds a command with `go build` and caches it by repo, package and
// checkout identity. The parallel runner uses it for the suite-pinned Ginkgo
// CLI, which must come from the suite's module for version parity.
func (w *Workspace) Tool(ctx context.Context, repo, checkout, cacheID, pkg string) (string, error) {
	if pkg == "" {
		return "", fmt.Errorf("workspace: empty tool package")
	}
	return w.buildTool(ctx, repo, checkout, cacheID, pkg)
}

// DevTool is Tool keyed by working-tree content.
func (w *Workspace) DevTool(ctx context.Context, repo, checkout, pkg string) (string, error) {
	key, err := w.SourceKey(ctx, checkout)
	if err != nil {
		return "", err
	}
	return w.buildTool(ctx, repo, checkout, "dev-"+shortHash(key), pkg)
}

func (w *Workspace) buildTool(ctx context.Context, repo, checkout, cacheID, pkg string) (string, error) {
	id := w.repoID(repo)
	cacheKey := id + "|build|" + pkg + "|" + runtime.Version() + "|" + runtime.GOOS + "/" + runtime.GOARCH
	dir := filepath.Join(w.Root, "bin", id, cacheID, shortHash(cacheKey))
	bin := filepath.Join(dir, "tool")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	mu := w.builds.get(cacheKey)
	mu.Lock()
	defer mu.Unlock()
	if _, err := os.Stat(bin); err == nil {
		record(ctx, "build_cache_hit", true)
		bumpActivity(dir)
		return bin, nil
	}
	record(ctx, "build_cache_hit", false)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("workspace: create bin: %w", err)
	}
	tmpFile, err := os.CreateTemp(dir, "tool-*.tmp")
	if err != nil {
		return "", fmt.Errorf("workspace: build temp %s: %w", cacheID, err)
	}
	tmp := tmpFile.Name()
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("workspace: build temp %s: %w", cacheID, err)
	}
	cmd := exec.CommandContext(ctx, "go", "build", "-o", tmp, pkg)
	cmd.Dir = checkout
	cmd.Env = withoutAuthEnv(os.Environ())
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("workspace: build tool %s: %w: %s", pkg, err, redactSecrets(string(out)))
	}
	if err := os.Rename(tmp, bin); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("workspace: cache tool %s: %w", cacheID, err)
	}
	return bin, nil
}

func withoutAuthEnv(env []string) []string {
	out := []string{}
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		if secrets.ReservedEnv(name) {
			continue
		}
		out = append(out, entry)
	}
	return out
}

func dropEnv(env []string, names ...string) []string {
	out := env[:0]
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		drop := false
		for _, want := range names {
			if strings.EqualFold(name, want) {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, entry)
		}
	}
	return out
}

// fetch updates the mirror from url, applying the project's auth.
func (w *Workspace) fetch(ctx context.Context, mirror, url string, auth Auth) error {
	var env []string
	if auth != (Auth{}) {
		self, _ := os.Executable()
		overrides, err := auth.env(self)
		if err != nil {
			return err
		}
		env = overrides
	}
	_, err := gitOutEnv(ctx, w.Root, env, "-C", mirror, "fetch", "--quiet", url,
		"+refs/heads/*:refs/remotes/origin/*", "+refs/tags/*:refs/tags/*")
	if err != nil {
		return fmt.Errorf("workspace: fetch: %w", err)
	}
	return nil
}

// resolveRef maps a commit, branch or tag to a full commit SHA.
func (w *Workspace) resolveRef(ctx context.Context, mirror, name string, isCommit bool) (string, error) {
	if isCommit {
		out, err := gitOut(ctx, w.Root, "-C", mirror, "rev-parse", "--verify", "--end-of-options", name+"^{commit}")
		if err != nil {
			return "", fmt.Errorf("workspace: resolve %s: %w", name, err)
		}
		return fullSHA(strings.TrimSpace(out))
	}
	for _, spec := range []string{
		"refs/remotes/origin/" + name + "^{commit}",
		"refs/tags/" + name + "^{commit}",
	} {
		out, err := gitOut(ctx, w.Root, "-C", mirror, "rev-parse", "--verify", "--end-of-options", spec)
		if err == nil {
			return fullSHA(strings.TrimSpace(out))
		}
	}
	return "", fmt.Errorf("workspace: %q is not a branch or tag of the repository", name)
}

func fullSHA(sha string) (string, error) {
	if !shaPattern.MatchString(sha) || len(sha) != 40 {
		return "", fmt.Errorf("workspace: invalid resolved sha %q", sha)
	}
	return sha, nil
}

func git(ctx context.Context, dir string, args ...string) error {
	_, err := gitOut(ctx, dir, args...)
	return err
}

func gitOut(ctx context.Context, dir string, args ...string) (string, error) {
	return gitOutEnv(ctx, dir, nil, args...)
}

// gitOutEnv runs git with per-project auth overrides, replacing ambient
// credential variables so the configured method always wins.
func gitOutEnv(ctx context.Context, dir string, extra []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	env := append(withoutAuthEnv(os.Environ()),
		"GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "SSH_ASKPASS=")
	for _, entry := range extra {
		name, _, _ := strings.Cut(entry, "=")
		env = append(dropEnv(env, name), entry)
	}
	cmd.Env = env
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
