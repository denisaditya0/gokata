package serve

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Queue is the run-dispatch port. The default implementation is an in-process
// semaphore plus an idempotency table; a Redis/SQS adapter can replace it when
// serve runs multi-replica.
type Queue struct {
	slots     chan struct{}
	mu        sync.Mutex
	submitted map[string]*submission
	now       func() time.Time
}

// submittedTTL bounds the idempotency table: keys older than this are swept
// once the table grows past a small floor, so a long-lived server does not
// accumulate one entry per pipeline forever.
const (
	submittedTTL   = 24 * time.Hour
	submittedFloor = 1024
)

type submission struct {
	id   string
	err  error
	done chan struct{}
	at   time.Time
}

func NewQueue(size int) *Queue {
	if size < 1 {
		size = 1
	}
	return &Queue{slots: make(chan struct{}, size), submitted: map[string]*submission{}, now: time.Now}
}

// Submit runs fn once per idempotencyKey and gives every concurrent caller
// the same result. An empty key always submits a new run.
func (q *Queue) Submit(ctx context.Context, key string, fn func(context.Context) (string, error)) (string, error) {
	if key == "" {
		return q.run(ctx, fn)
	}

	q.mu.Lock()
	if existing, ok := q.submitted[key]; ok {
		existing.at = q.now()
		q.mu.Unlock()
		select {
		case <-existing.done:
			return existing.id, existing.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	q.pruneLocked()
	entry := &submission{done: make(chan struct{}), at: q.now()}
	q.submitted[key] = entry
	q.mu.Unlock()
	defer close(entry.done)

	id, err := q.run(ctx, fn)
	q.mu.Lock()
	entry.id, entry.err = id, err
	if err != nil {
		// A failed submission must not poison retries. Callers already waiting
		// on this entry still receive the original error.
		delete(q.submitted, key)
	}
	q.mu.Unlock()
	return id, err
}

func (q *Queue) run(ctx context.Context, fn func(context.Context) (string, error)) (string, error) {
	select {
	case q.slots <- struct{}{}:
		defer func() { <-q.slots }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	return fn(ctx)
}

// ErrQueueClosed is part of the port's error vocabulary for adapters.
var ErrQueueClosed = errors.New("serve: queue closed")

// pruneLocked sweeps expired keys once the table is large enough for the scan
// to be worth it. The caller holds the lock.
func (q *Queue) pruneLocked() {
	if len(q.submitted) < submittedFloor {
		return
	}
	cutoff := q.now().Add(-submittedTTL)
	for key, entry := range q.submitted {
		if entry.at.Before(cutoff) {
			delete(q.submitted, key)
		}
	}
}
