package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// PruneResult reports what Prune removed (or would remove, in dry-run mode).
type PruneResult struct {
	Checkouts int `json:"checkouts"`
	Binaries  int `json:"binaries"`
}

// Prune removes checkouts and build directories untouched for olderThan. The
// mirror is kept: refetching it is the expensive part. Reused checkouts and
// cache hits bump their mtime, so a live run's checkout is never old; prune is
// still run while the server is idle, because a run can start between scan and
// delete.
func (w *Workspace) Prune(ctx context.Context, olderThan time.Duration, dryRun bool) (PruneResult, error) {
	if olderThan <= 0 {
		return PruneResult{}, fmt.Errorf("workspace: prune needs a positive age")
	}
	cutoff := time.Now().Add(-olderThan)
	var result PruneResult

	if err := w.pruneLeaves(ctx, filepath.Join(w.Root, "checkouts"), 2, cutoff, dryRun, &result.Checkouts); err != nil {
		return result, err
	}
	if err := w.pruneLeaves(ctx, filepath.Join(w.Root, "bin"), 3, cutoff, dryRun, &result.Binaries); err != nil {
		return result, err
	}
	return result, nil
}

// pruneLeaves walks depth levels of directories and removes the leaves whose
// modification time is before cutoff.
func (w *Workspace) pruneLeaves(ctx context.Context, base string, depth int, cutoff time.Time, dryRun bool, removed *int) error {
	if _, err := os.Stat(base); os.IsNotExist(err) {
		return nil
	}
	var walk func(dir string, level int) error
	walk = func(dir string, level int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return fmt.Errorf("workspace: prune %s: %w", dir, err)
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			path := filepath.Join(dir, entry.Name())
			if level < depth {
				if err := walk(path, level+1); err != nil {
					return err
				}
				continue
			}
			info, err := entry.Info()
			if err != nil || !info.ModTime().Before(cutoff) {
				continue
			}
			*removed++
			if dryRun {
				continue
			}
			if err := os.RemoveAll(path); err != nil {
				return fmt.Errorf("workspace: prune %s: %w", path, err)
			}
		}
		return nil
	}
	return walk(base, 1)
}
