package store

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrNotFound is returned when a run or artifact does not exist.
var ErrNotFound = errors.New("store: not found")

// MaxArtifactBytes bounds a single stored artifact.
const MaxArtifactBytes = 16 << 20

// CheckArtifactSize rejects artifacts above MaxArtifactBytes.
func CheckArtifactSize(id, name string, size int64) error {
	if size > MaxArtifactBytes {
		return fmt.Errorf("store: artifact %s/%s is %d bytes (max %d)", id, name, size, MaxArtifactBytes)
	}
	return nil
}

// Run is one recorded execution. Status is a terminal or intermediate state
// name from the runner; the store does not interpret it. Ref is what the client
// asked for; SHA is the commit that ref resolved to; Filter is the label
// filter applied to select specs, so a smoke run stays distinguishable from a
// full-suite run in trend and gate output.
type Run struct {
	ID        string              `json:"id"`
	Project   string              `json:"project,omitempty"`
	Repo      string              `json:"repo,omitempty"`
	Ref       string              `json:"ref,omitempty"`
	SHA       string              `json:"sha,omitempty"`
	Seed      int64               `json:"seed,omitempty"`
	Filter    string              `json:"filter,omitempty"`
	Status    string              `json:"status"`
	CreatedAt time.Time           `json:"createdAt"`
	UpdatedAt time.Time           `json:"updatedAt"`
	Labels    map[string][]string `json:"labels,omitempty"`
}

// Policy keeps at most MaxRuns runs (0 = no count limit) and drops runs older
// than MaxAge (0 = no age limit).
type Policy struct {
	MaxRuns int
	MaxAge  time.Duration
}

// Store persists runs and their artifacts.
type Store interface {
	Put(ctx context.Context, run Run) error
	Get(ctx context.Context, id string) (Run, error)
	List(ctx context.Context) ([]Run, error)
	// Remove is idempotent: removing a missing run is not an error.
	Remove(ctx context.Context, id string) error
	PutArtifact(ctx context.Context, id, name string, data []byte) error
	GetArtifact(ctx context.Context, id, name string) ([]byte, error)
	Retain(ctx context.Context, policy Policy) (int, error)
}

// ErrUnsupportedPage reports a page filter a backend cannot express (sqlite
// has no label index). Callers fall back to Store.List.
var ErrUnsupportedPage = errors.New("store: page filter unsupported")

// LabelFilter requires one label namespace to contain value.
type LabelFilter struct {
	Namespace string
	Value     string
}

// Page selects a slice of runs. Limit 0 means "all"; Offset is clamped to the
// filtered total. Filters are ANDed, matching GET /v1/runs.
type Page struct {
	Limit    int
	Offset   int
	Project  string
	Ref      string
	Statuses []string
	Labels   []LabelFilter
}

// Match reports whether run satisfies the page filters (not the slice).
func (p Page) Match(run Run) bool {
	if p.Project != "" && run.Project != p.Project {
		return false
	}
	if p.Ref != "" && run.Ref != p.Ref {
		return false
	}
	if len(p.Statuses) > 0 {
		found := false
		for _, status := range p.Statuses {
			if run.Status == status {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	for _, label := range p.Labels {
		found := false
		for _, value := range run.Labels[label.Namespace] {
			if value == label.Value {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// Filter keeps the runs matching the page filters.
func (p Page) Filter(runs []Run) []Run {
	out := make([]Run, 0, len(runs))
	for _, run := range runs {
		if p.Match(run) {
			out = append(out, run)
		}
	}
	return out
}

// Slice returns the page window and the filtered total.
func (p Page) Slice(runs []Run) ([]Run, int) {
	offset := p.Offset
	if offset < 0 {
		offset = 0
	}
	if offset > len(runs) {
		offset = len(runs)
	}
	end := len(runs)
	if p.Limit > 0 && offset+p.Limit < end {
		end = offset + p.Limit
	}
	return runs[offset:end], len(runs)
}

// PagedStore lists one filtered page and its total in a single call. It is
// optional: serve falls back to List when a store does not implement it.
type PagedStore interface {
	ListPage(ctx context.Context, page Page) ([]Run, int, error)
}

// CounterStore reports project -> status -> count without listing runs. An
// empty project is reported as "default". Optional, like PagedStore.
type CounterStore interface {
	Counts(ctx context.Context) (map[string]map[string]int, error)
}
