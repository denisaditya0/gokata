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
// asked for; SHA is the commit that ref resolved to.
type Run struct {
	ID        string              `json:"id"`
	Project   string              `json:"project,omitempty"`
	Repo      string              `json:"repo,omitempty"`
	Ref       string              `json:"ref,omitempty"`
	SHA       string              `json:"sha,omitempty"`
	Seed      int64               `json:"seed,omitempty"`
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
