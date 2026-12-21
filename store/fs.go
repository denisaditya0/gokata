package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// FS stores runs under Root/runs/<id>, with artifacts beside run.json.
type FS struct {
	Root string

	mu         sync.RWMutex
	generation uint64
	cache      []Run
	cacheValid bool
}

var (
	idPattern   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	namePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
)

func NewFS(root string) (*FS, error) {
	if root == "" {
		return nil, errors.New("store: empty root")
	}
	if err := os.MkdirAll(filepath.Join(root, "runs"), 0755); err != nil {
		return nil, fmt.Errorf("store: create root: %w", err)
	}
	return &FS{Root: root}, nil
}

func (f *FS) runDir(id string) (string, error) {
	if !idPattern.MatchString(id) || windowsReserved(id) {
		return "", fmt.Errorf("store: invalid run id %q", id)
	}
	return filepath.Join(f.Root, "runs", id), nil
}

func (f *FS) artifactPath(id, name string) (string, error) {
	dir, err := f.runDir(id)
	if err != nil {
		return "", err
	}
	if !namePattern.MatchString(name) || name == "." || name == ".." ||
		strings.HasSuffix(name, ".") || windowsReserved(name) {
		return "", fmt.Errorf("store: invalid artifact name %q", name)
	}
	return filepath.Join(dir, "artifacts", name), nil
}

// windowsReserved rejects device names that would redirect file operations on
// Windows, even though the characters themselves pass the pattern.
func windowsReserved(name string) bool {
	base := name
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	switch strings.ToUpper(base) {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(base) == 4 {
		prefix, digit := strings.ToUpper(base[:3]), base[3]
		if (prefix == "COM" || prefix == "LPT") && digit >= '1' && digit <= '9' {
			return true
		}
	}
	return false
}

func (f *FS) Put(ctx context.Context, run Run) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.invalidateLocked()

	dir, err := f.runDir(run.ID)
	if err != nil {
		return err
	}
	if run.CreatedAt.IsZero() {
		run.CreatedAt = time.Now().UTC()
	}
	if run.UpdatedAt.IsZero() {
		run.UpdatedAt = run.CreatedAt
	}
	data, err := json.MarshalIndent(run, "", "  ")
	if err != nil {
		return fmt.Errorf("store: encode run %s: %w", run.ID, err)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("store: create run dir: %w", err)
	}
	return atomicWrite(ctx, filepath.Join(dir, "run.json"), data)
}

func (f *FS) Get(ctx context.Context, id string) (Run, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()

	dir, err := f.runDir(id)
	if err != nil {
		return Run{}, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if errors.Is(err, os.ErrNotExist) {
		return Run{}, fmt.Errorf("%w: run %s", ErrNotFound, id)
	}
	if err != nil {
		return Run{}, fmt.Errorf("store: read run %s: %w", id, err)
	}
	var run Run
	if err := json.Unmarshal(data, &run); err != nil {
		return Run{}, fmt.Errorf("store: decode run %s: %w", id, err)
	}
	return run, ctx.Err()
}

func (f *FS) List(ctx context.Context) ([]Run, error) {
	runs, err := f.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	return append([]Run(nil), runs...), ctx.Err()
}

// ListPage filters and slices the cached run index. The filesystem backend
// still decodes every run once; the index makes later pages O(1) in I/O.
func (f *FS) ListPage(ctx context.Context, page Page) ([]Run, int, error) {
	runs, err := f.snapshot(ctx)
	if err != nil {
		return nil, 0, err
	}
	window, total := page.Slice(page.Filter(runs))
	out := append([]Run(nil), window...)
	if out == nil {
		out = []Run{}
	}
	return out, total, ctx.Err()
}

// Counts reports project -> status -> count from the cached index.
func (f *FS) Counts(ctx context.Context) (map[string]map[string]int, error) {
	runs, err := f.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	counts := map[string]map[string]int{}
	for _, run := range runs {
		project := run.Project
		if project == "" {
			project = "default"
		}
		if counts[project] == nil {
			counts[project] = map[string]int{}
		}
		counts[project][run.Status]++
	}
	return counts, ctx.Err()
}

func (f *FS) invalidateLocked() {
	f.generation++
	f.cacheValid = false
}

// snapshot returns the sorted run index, scanning the directory once. A
// mutation that lands during the scan bumps the generation, so its result is
// not cached.
func (f *FS) snapshot(ctx context.Context) ([]Run, error) {
	f.mu.RLock()
	cached, valid, generation := f.cache, f.cacheValid, f.generation
	f.mu.RUnlock()
	if valid {
		return cached, ctx.Err()
	}

	f.mu.RLock()
	entries, err := os.ReadDir(filepath.Join(f.Root, "runs"))
	f.mu.RUnlock()
	if err != nil {
		return nil, fmt.Errorf("store: list runs: %w", err)
	}
	runs, err := decodeRuns(entries, f.Root)
	if err != nil {
		return nil, err
	}

	f.mu.Lock()
	if f.generation == generation {
		f.cache, f.cacheValid = runs, true
	}
	f.mu.Unlock()
	return runs, ctx.Err()
}

func (f *FS) Remove(ctx context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.invalidateLocked()

	dir, err := f.runDir(id)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("store: remove run %s: %w", id, err)
	}
	return ctx.Err()
}

func (f *FS) PutArtifact(ctx context.Context, id, name string, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	path, err := f.artifactPath(id, name)
	if err != nil {
		return err
	}
	if err := CheckArtifactSize(id, name, int64(len(data))); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("store: create artifacts: %w", err)
	}
	return atomicWrite(ctx, path, data)
}

func (f *FS) GetArtifact(ctx context.Context, id, name string) ([]byte, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()

	path, err := f.artifactPath(id, name)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: artifact %s/%s", ErrNotFound, id, name)
	}
	if err != nil {
		return nil, fmt.Errorf("store: read artifact %s/%s: %w", id, name, err)
	}
	if err := CheckArtifactSize(id, name, info.Size()); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("store: read artifact %s/%s: %w", id, name, err)
	}
	return data, ctx.Err()
}

// Retain deletes runs older than MaxAge and the oldest runs beyond MaxRuns.
// It returns the number of runs removed.
func (f *FS) Retain(ctx context.Context, policy Policy) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.invalidateLocked()

	if policy.MaxRuns < 0 || policy.MaxAge < 0 {
		return 0, errors.New("store: negative retention policy")
	}
	runs, err := f.listLocked()
	if err != nil {
		return 0, err
	}
	remove := map[string]bool{}
	if policy.MaxAge > 0 {
		cutoff := time.Now().Add(-policy.MaxAge)
		for _, run := range runs {
			if run.CreatedAt.Before(cutoff) {
				remove[run.ID] = true
			}
		}
	}
	if policy.MaxRuns > 0 {
		var kept []Run
		for _, run := range runs {
			if !remove[run.ID] {
				kept = append(kept, run)
			}
		}
		// runs are oldest first, so the front of the kept slice is expendable.
		for i := 0; i < len(kept)-policy.MaxRuns; i++ {
			remove[kept[i].ID] = true
		}
	}
	// Deterministic order makes partial deletion under cancellation predictable.
	ids := make([]string, 0, len(remove))
	for id := range remove {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	deleted := 0
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return deleted, err
		}
		dir, err := f.runDir(id)
		if err != nil {
			return deleted, err
		}
		if err := os.RemoveAll(dir); err != nil {
			return deleted, fmt.Errorf("store: retain %s: %w", id, err)
		}
		deleted++
	}
	return deleted, nil
}

func (f *FS) listLocked() ([]Run, error) {
	entries, err := os.ReadDir(filepath.Join(f.Root, "runs"))
	if err != nil {
		return nil, fmt.Errorf("store: list runs: %w", err)
	}
	return decodeRuns(entries, f.Root)
}

func decodeRuns(entries []os.DirEntry, root string) ([]Run, error) {
	var runs []Run
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, "runs", entry.Name(), "run.json"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("store: read run %s: %w", entry.Name(), err)
		}
		var run Run
		if err := json.Unmarshal(data, &run); err != nil {
			// One corrupt record must not hide every other run.
			continue
		}
		runs = append(runs, run)
	}
	sort.Slice(runs, func(i, j int) bool {
		if runs[i].CreatedAt.Equal(runs[j].CreatedAt) {
			return runs[i].ID < runs[j].ID
		}
		return runs[i].CreatedAt.Before(runs[j].CreatedAt)
	})
	return runs, nil
}

// atomicWrite avoids leaving a half-written file after a crash.
func atomicWrite(ctx context.Context, path string, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-")
	if err != nil {
		return fmt.Errorf("store: temp file: %w", err)
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("store: write %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("store: close %s: %w", path, err)
	}
	// os.Rename replaces an existing file on both Unix and Windows (Go uses
	// MoveFileEx with MOVEFILE_REPLACE_EXISTING on Windows). Removing the
	// destination first would leave a data-loss window if the rename failed.
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("store: rename %s: %w", path, err)
	}
	return nil
}
