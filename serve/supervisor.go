package serve

import (
	"context"
	"fmt"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/suite"
	"github.com/denisaditya0/gokata/workspace"
)

// maxPending bounds the queue so a flood of triggers fails fast instead of
// growing without limit.
const maxPending = 256

// Supervisor owns run slots and dispatches runs to their project's runner. It
// implements the same ports as Projects, but Start only enqueues: the run is
// executed by a worker so the trigger returns immediately.
type Supervisor struct {
	projects *Projects
	store    store.Store
	slots    int
	caps     map[string]int

	baseCtx    context.Context
	cancelBase context.CancelFunc

	mu         sync.Mutex
	wake       chan struct{}
	pending    []*job
	live       map[string]*slot
	running    int
	perProject map[string]int
	closed     bool

	wg       sync.WaitGroup
	loopDone chan struct{}
}

type job struct {
	run     store.Run
	req     RunRequest
	project string
}

type slot struct {
	project   string
	startedAt time.Time
}

// QueueSnapshot is the GET /v1/queue payload.
type QueueSnapshot struct {
	Slots   int       `json:"slots"`
	Running int       `json:"running"`
	Waiting int       `json:"waiting"`
	Live    []LiveRun `json:"live"`
}

type LiveRun struct {
	RunID     string    `json:"runId"`
	Project   string    `json:"project"`
	StartedAt time.Time `json:"startedAt"`
}

// QueueReporter exposes scheduler state for GET /v1/queue.
type QueueReporter interface {
	Queue() QueueSnapshot
}

// HealthReporter exposes readiness beyond a plain liveness probe.
type HealthReporter interface {
	Healthy() bool
}

func NewSupervisor(projects *Projects, st store.Store, slots int, caps map[string]int) *Supervisor {
	if slots < 1 {
		slots = 1
	}
	baseCtx, cancel := context.WithCancel(context.Background())
	s := &Supervisor{
		projects:   projects,
		store:      st,
		slots:      slots,
		caps:       caps,
		baseCtx:    baseCtx,
		cancelBase: cancel,
		wake:       make(chan struct{}),
		live:       map[string]*slot{},
		perProject: map[string]int{},
		loopDone:   make(chan struct{}),
	}
	go s.loop()
	return s
}

// Start enqueues a run. The caller gets its id back immediately; progress is
// read from the store or the run's SSE stream.
func (s *Supervisor) Start(_ context.Context, run store.Run, req RunRequest) error {
	name, err := s.projects.ResolveProject(req.Project)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return fmt.Errorf("serve: the server is shutting down")
	}
	if len(s.pending) >= maxPending {
		waiting := len(s.pending)
		s.mu.Unlock()
		return fmt.Errorf("serve: queue is full (%d waiting)", waiting)
	}
	s.pending = append(s.pending, &job{run: run, req: req, project: name})
	s.mu.Unlock()
	s.signal()
	return nil
}

func (s *Supervisor) loop() {
	defer close(s.loopDone)
	for {
		for {
			s.mu.Lock()
			next := s.pickLocked()
			if next == nil {
				s.mu.Unlock()
				break
			}
			s.live[next.run.ID] = &slot{project: next.project, startedAt: time.Now()}
			s.running++
			s.perProject[next.project]++
			// Add while holding the lock: Close must never call Wait between
			// the increment and the Add.
			s.wg.Add(1)
			s.mu.Unlock()

			go s.execute(next)
		}

		s.mu.Lock()
		if s.closed && len(s.pending) == 0 && s.running == 0 {
			s.mu.Unlock()
			return
		}
		wake := s.wake
		s.mu.Unlock()
		<-wake
	}
}

// pickLocked returns the next runnable job, honouring the global slot count and
// each project's cap. The caller holds the lock.
func (s *Supervisor) pickLocked() *job {
	if s.closed || s.running >= s.slots {
		return nil
	}
	for i, next := range s.pending {
		if limit := s.capFor(next.project); limit > 0 && s.perProject[next.project] >= limit {
			continue
		}
		s.pending = append(s.pending[:i], s.pending[i+1:]...)
		return next
	}
	return nil
}

func (s *Supervisor) capFor(project string) int {
	if limit, ok := s.caps[project]; ok && limit > 0 {
		return limit
	}
	return 0
}

func (s *Supervisor) signal() {
	s.mu.Lock()
	close(s.wake)
	s.wake = make(chan struct{})
	s.mu.Unlock()
}

func (s *Supervisor) execute(next *job) {
	defer s.wg.Done()
	defer func() {
		if recovered := recover(); recovered != nil {
			fmt.Fprintf(os.Stderr, "serve: run %s panicked: %v\n", next.run.ID, recovered)
			s.markPanic(next.run, recovered)
		}
		s.mu.Lock()
		s.running--
		s.perProject[next.project]--
		delete(s.live, next.run.ID)
		s.mu.Unlock()
		s.signal()
	}()

	ctx, cancel := context.WithCancel(s.baseCtx)
	defer cancel()
	// A run cancelled while queued must not execute.
	if current, err := s.store.Get(ctx, next.run.ID); err == nil && terminal(current.Status) {
		return
	}
	runner, ok := s.projects.byName[next.project]
	if !ok {
		return
	}
	if err := runner.Start(ctx, next.run, next.req); err != nil {
		fmt.Fprintf(os.Stderr, "serve: run %s: %v\n", next.run.ID, err)
	}
}

func (s *Supervisor) markPanic(run store.Run, recovered any) {
	ctx := context.WithoutCancel(s.baseCtx)
	current, err := s.store.Get(ctx, run.ID)
	if err == nil && terminal(current.Status) {
		return
	}
	if err == nil {
		run = current
	}
	run.Status = "error"
	run.UpdatedAt = time.Now().UTC()
	_ = s.store.Put(ctx, run)
	_ = s.store.PutArtifact(ctx, run.ID, "panic.txt", []byte(fmt.Sprintf("runner panicked: %v", recovered)))
}

// Close stops the loop, cancels live runs and waits for them to finish or for
// ctx to expire.
func (s *Supervisor) Close(ctx context.Context) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	ids := make([]string, 0, len(s.live))
	for id := range s.live {
		ids = append(ids, id)
	}
	pending := s.pending
	s.pending = nil
	s.mu.Unlock()
	s.signal()

	// Mark live and queued runs cancelled before their contexts die, so a drain
	// is not reported as an infrastructure error and nothing stays queued.
	for _, id := range ids {
		_ = s.projects.Cancel(context.WithoutCancel(ctx), id)
	}
	for _, next := range pending {
		_ = s.projects.Cancel(context.WithoutCancel(ctx), next.run.ID)
	}
	s.cancelBase()

	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		<-s.loopDone
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Queue reports scheduler state.
func (s *Supervisor) Queue() QueueSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	live := make([]LiveRun, 0, len(s.live))
	for id, slot := range s.live {
		live = append(live, LiveRun{RunID: id, Project: slot.project, StartedAt: slot.startedAt})
	}
	sort.Slice(live, func(i, j int) bool { return live[i].RunID < live[j].RunID })
	return QueueSnapshot{Slots: s.slots, Running: s.running, Waiting: len(s.pending), Live: live}
}

// Healthy implements HealthReporter.
func (s *Supervisor) Healthy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.closed
}

// The remaining methods delegate to the project dispatcher so Supervisor can
// stand in for it wherever the server expects a Runner.

func (s *Supervisor) ValidateRequest(req RunRequest) error {
	return s.projects.ValidateRequest(req)
}

func (s *Supervisor) Cancel(ctx context.Context, id string) error {
	return s.projects.Cancel(ctx, id)
}

func (s *Supervisor) ResolveProject(name string) (string, error) {
	return s.projects.ResolveProject(name)
}

func (s *Supervisor) Names() []string { return s.projects.Names() }

// Model implements ProjectModelLoader.
func (s *Supervisor) Model(ctx context.Context, project string) (suite.Model, error) {
	return s.projects.Model(ctx, project)
}

func (s *Supervisor) Refs(ctx context.Context, project string, refresh bool) (workspace.Refs, error) {
	return s.projects.Refs(ctx, project, refresh)
}

func (s *Supervisor) DefaultBranch(project string) string {
	return s.projects.DefaultBranch(project)
}

func (s *Supervisor) Deadline(id string) (time.Duration, time.Duration, error) {
	return s.projects.Deadline(id)
}

func (s *Supervisor) SetDeadline(id string, limit time.Duration) (time.Duration, error) {
	return s.projects.SetDeadline(id, limit)
}

// RecoverRuns marks runs left non-terminal by a restart as errors, so the
// console never shows a phantom "running" run.
func RecoverRuns(ctx context.Context, st store.Store) (int, error) {
	runs, err := st.List(ctx)
	if err != nil {
		return 0, err
	}
	recovered := 0
	for _, run := range runs {
		if terminal(run.Status) {
			continue
		}
		previous := run.Status
		run.Status = "error"
		run.UpdatedAt = time.Now().UTC()
		if err := st.Put(ctx, run); err != nil {
			return recovered, err
		}
		note := fmt.Sprintf("run was %s when the server restarted", previous)
		_ = st.PutArtifact(ctx, run.ID, "interrupted.txt", []byte(note))
		recovered++
	}
	return recovered, nil
}
