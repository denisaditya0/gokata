package serve

import (
	"context"
	"errors"
	"sync"
)

// Queue is the run-dispatch port. The default implementation is an in-process
// semaphore plus an idempotency table; a Redis/SQS adapter can replace it when
// serve runs multi-replica.
type Queue struct {
	slots     chan struct{}
	mu        sync.Mutex
	submitted map[string]*submission
}

type submission struct {
	id   string
	err  error
	done chan struct{}
}

func NewQueue(size int) *Queue {
	if size < 1 {
		size = 1
	}
	return &Queue{slots: make(chan struct{}, size), submitted: map[string]*submission{}}
}

// Submit runs fn once per idempotencyKey and gives every concurrent caller
// the same result. An empty key always submits a new run.
func (q *Queue) Submit(ctx context.Context, key string, fn func(context.Context) (string, error)) (string, error) {
	if key == "" {
		return q.run(ctx, fn)
	}

	q.mu.Lock()
	if existing, ok := q.submitted[key]; ok {
		q.mu.Unlock()
		select {
		case <-existing.done:
			return existing.id, existing.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	entry := &submission{done: make(chan struct{})}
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
