package serve

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/graph"
	"github.com/denisaditya0/gokata/graph/render"
	"github.com/denisaditya0/gokata/lint"
	"github.com/denisaditya0/gokata/report"
	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/suite"
	"github.com/denisaditya0/gokata/workspace"
)

// Server holds only immutable config plus ports. Every mutable run fact is
// read from or written to Store.
type Server struct {
	Store        store.Store
	Model        suite.Model
	Runner       Runner
	Queue        *Queue
	ScenariosDir string
	StepsDir     string
	ConfigPath   string
	Auth         Middleware
	Source       *SourceService // nil outside --dev mode
	Pprof        bool           // opt-in /debug/pprof/ on the API mux
	// MaxProcs caps RunRequest.Procs; zero leaves the cap to the runner
	// (runtime.NumCPU()).
	MaxProcs int

	limits      endpointLimits
	sse         sseGate
	projections projectionCache

	metricsMu     sync.Mutex
	metricsAt     time.Time
	metricsCounts map[string]map[string]int
	now           func() time.Time // test seam for the metrics cache
}

func New(st store.Store, model suite.Model) *Server {
	s := &Server{Store: st, Model: model, Queue: NewQueue(1)}
	s.limits.init()
	return s
}

func (s *Server) Handler() http.Handler {
	s.limits.init()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/suite", s.getModel)
	mux.HandleFunc("GET /v1/suite/journey", s.getJourney)
	mux.HandleFunc("GET /v1/suite/coverage", s.getCoverage)
	mux.HandleFunc("GET /v1/source/status", s.getSourceStatus)
	mux.HandleFunc("POST /v1/source/rebuild", s.postSourceRebuild)
	mux.HandleFunc("GET /v1/suite/mindmap", s.getMindmap)
	mux.HandleFunc("GET /v1/suite/keywords", s.getKeywords)
	mux.HandleFunc("GET /v1/projects", s.listProjects)
	mux.HandleFunc("GET /v1/projects/{p}/refs", s.listProjectRefs)
	mux.HandleFunc("GET /v1/queue", s.getQueue)
	mux.HandleFunc("GET /v1/scenarios", s.listScenarios)
	mux.HandleFunc("POST /v1/scenarios", s.writeScenario)
	mux.HandleFunc("POST /v1/lint", s.postLint)
	mux.HandleFunc("POST /v1/runs", s.postRun)
	mux.HandleFunc("GET /v1/runs", s.listRuns)
	mux.HandleFunc("GET /v1/runs/trend", s.getTrend)
	mux.HandleFunc("GET /v1/runs/flakes", s.getFlakes)
	mux.HandleFunc("GET /v1/runs/{id}", s.getRun)
	mux.HandleFunc("GET /v1/runs/{id}/events", s.runEvents)
	mux.HandleFunc("GET /v1/runs/{id}/history", s.runHistory)
	mux.HandleFunc("GET /v1/runs/{id}/report", s.getReport)
	mux.HandleFunc("POST /v1/runs/{id}/cancel", s.cancelRun)
	mux.HandleFunc("POST /v1/runs/{id}/deadline", s.postRunDeadline)
	mux.HandleFunc("GET /v1/runs/{id}/timings", s.getTimings)
	mux.HandleFunc("DELETE /v1/runs/{id}", s.deleteRun)
	if s.Pprof {
		mux.Handle("/debug/pprof/", pprofHandler())
	}
	var api http.Handler = mux
	if s.Auth != nil {
		api = s.Auth(api)
	}
	root := http.NewServeMux()
	root.HandleFunc("GET /healthz", healthz)
	root.HandleFunc("GET /readyz", s.readyz)
	root.HandleFunc("GET /metrics", s.getMetrics)
	root.Handle("/", api)
	return securityHeaders(root)
}

func healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok\n"))
}

// readyz reports whether the runner can accept work; a draining server does not.
func (s *Server) readyz(w http.ResponseWriter, _ *http.Request) {
	healthy := true
	if reporter, ok := s.Runner.(HealthReporter); ok {
		healthy = reporter.Healthy()
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if !healthy {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("draining\n"))
		return
	}
	_, _ = w.Write([]byte("ok\n"))
}

func (s *Server) getQueue(w http.ResponseWriter, r *http.Request) {
	reporter, ok := s.Runner.(QueueReporter)
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, reporter.Queue())
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// getJourney exposes the redacted journey projection for the web app.
func (s *Server) getJourney(w http.ResponseWriter, r *http.Request) {
	model, err := s.projectModel(r)
	if err != nil {
		writeModelError(w, err)
		return
	}
	data, err := s.projections.journeyBytes(model, func(model suite.Model) ([]byte, error) {
		return render.JourneyJSON(graph.BuildJourney(model))
	})
	if err != nil {
		writeInternalError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

// getCoverage exposes the suite-only coverage matrix (K002/K008/K003) for
// the console's coverage-gap view. It is a projection, not live traffic.
func (s *Server) getCoverage(w http.ResponseWriter, r *http.Request) {
	model, err := s.projectModel(r)
	if err != nil {
		writeModelError(w, err)
		return
	}
	data, err := s.projections.coverageBytes(model, func(model suite.Model) ([]byte, error) {
		return redactJSON(graph.BuildCoverage(model))
	})
	if err != nil {
		writeInternalError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

func (s *Server) getModel(w http.ResponseWriter, r *http.Request) {
	model, err := s.projectModel(r)
	if err != nil {
		writeModelError(w, err)
		return
	}
	data, err := model.RedactedJSON()
	if err != nil {
		writeInternalError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

func (s *Server) getMindmap(w http.ResponseWriter, r *http.Request) {
	model, err := s.projectModel(r)
	if err != nil {
		writeModelError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(events.RedactText(render.MindmapMermaid(graph.BuildMindmap(model)))))
}

func (s *Server) getKeywords(w http.ResponseWriter, r *http.Request) {
	model, err := s.projectModel(r)
	if err != nil {
		writeModelError(w, err)
		return
	}
	data, err := redactJSON(model.Keywords)
	if err != nil {
		writeInternalError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

// redactJSON marshals a typed model value, masks credential-shaped fields and
// returns bytes safe to write at an output boundary.
// redactEventLine re-redacts one stored NDJSON record, including nested
// credential-shaped values, so SSE and /history agree on the same artifact.
func redactEventLine(line string) string {
	var value any
	if err := json.Unmarshal([]byte(line), &value); err != nil {
		return events.RedactText(line)
	}
	data, err := json.Marshal(events.Redact(value))
	if err != nil {
		return events.RedactText(line)
	}
	return string(data)
}

func writeRedactedJSON(w http.ResponseWriter, value any) {
	data, err := redactJSON(value)
	if err != nil {
		writeInternalError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

func redactJSON(value any) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return nil, err
	}
	return json.Marshal(events.Redact(generic))
}

func (s *Server) postLint(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.Load(s.ConfigPath)
	if err != nil {
		http.Error(w, "lint config: "+err.Error(), http.StatusBadRequest)
		return
	}
	scenarios := s.ScenariosDir
	if scenarios == "" {
		scenarios = "scenarios"
	}
	steps := s.StepsDir
	if steps == "" {
		steps = "tests/steps"
	}
	report, err := lint.RunPathsWithConfig(scenarios, steps, cfg)
	if err != nil {
		http.Error(w, "lint: "+err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) postRun(w http.ResponseWriter, r *http.Request) {
	if s.Runner == nil {
		http.Error(w, "serve: no runner configured (set --binary or --repo)", http.StatusServiceUnavailable)
		return
	}
	if !sameOriginWrite(r) {
		http.Error(w, "runs: cross-origin write rejected", http.StatusForbidden)
		return
	}
	var req RunRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(&req); err != nil {
		http.Error(w, "runs: invalid body: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err := validateRunRequest(req); err != nil {
		http.Error(w, "runs: "+err.Error(), http.StatusBadRequest)
		return
	}
	if s.MaxProcs > 0 && req.Procs > s.MaxProcs {
		req.Procs = s.MaxProcs
	}
	if validator, ok := s.Runner.(RequestValidator); ok {
		if err := validator.ValidateRequest(req); err != nil {
			http.Error(w, "runs: "+err.Error(), http.StatusBadRequest)
			return
		}
	}
	project, err := resolvedProject(s.Runner, req.Project)
	if err != nil {
		http.Error(w, "runs: "+err.Error(), http.StatusBadRequest)
		return
	}
	if ok, wait := s.limits.allowRun(); !ok {
		writeRateLimited(w, wait, "runs: rate limit exceeded")
		return
	}
	id, err := newRunID()
	if err != nil {
		writeInternalError(w, err)
		return
	}
	run := store.Run{
		ID: id, Project: project, Ref: req.Ref, Seed: req.Seed, Status: "queued", Labels: req.Labels,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := s.Store.Put(r.Context(), run); err != nil {
		writeInternalError(w, err)
		return
	}

	// Namespace the key by project: the same CI retry key in two repositories
	// must not collapse into one run.
	key := req.IdempotencyKey
	if key != "" {
		key = project + "|" + key
	}
	submitted, err := s.Queue.Submit(r.Context(), key, func(ctx context.Context) (string, error) {
		// A successful retry must not start a second run.
		if err := s.Runner.Start(ctx, run, req); err != nil {
			return "", err
		}
		return id, nil
	})
	if err != nil {
		// A fetch/build failure is persisted as an error run; keep it visible.
		// An unstarted attempt has no outcome and is removed.
		storeCtx := context.WithoutCancel(r.Context())
		if current, getErr := s.Store.Get(storeCtx, id); getErr == nil && terminal(current.Status) {
			writeJSON(w, http.StatusAccepted, map[string]string{"runId": id})
			return
		}
		_ = s.Store.Remove(storeCtx, id)
		writeInternalError(w, err)
		return
	}
	if submitted != id {
		// An idempotent retry won: this newly persisted queued record never ran.
		_ = s.Store.Remove(context.WithoutCancel(r.Context()), id)
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"runId": submitted})
}

func (s *Server) listRuns(w http.ResponseWriter, r *http.Request) {
	page, err := pageFromRequest(r)
	if err != nil {
		http.Error(w, "runs: "+err.Error(), http.StatusBadRequest)
		return
	}
	// Label filters fall back to List: no shipped backend indexes labels.
	if len(page.Labels) == 0 {
		if paged, ok := s.Store.(store.PagedStore); ok {
			runs, total, err := paged.ListPage(r.Context(), page)
			if err == nil {
				writeRunPage(w, runs, total)
				return
			}
			if !errors.Is(err, store.ErrUnsupportedPage) {
				writeInternalError(w, err)
				return
			}
		}
	}
	runs, err := s.Store.List(r.Context())
	if err != nil {
		writeInternalError(w, err)
		return
	}
	window, total := page.Slice(page.Filter(runs))
	writeRunPage(w, window, total)
}

func writeRunPage(w http.ResponseWriter, runs []store.Run, total int) {
	if runs == nil {
		runs = []store.Run{}
	}
	w.Header().Set("X-Total-Count", strconv.Itoa(total))
	writeRedactedJSON(w, runs)
}

func (s *Server) getRun(w http.ResponseWriter, r *http.Request) {
	run, err := s.Store.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeRedactedJSON(w, run)
}

// DeadlineRequest sets an absolute deadline or adds time to the current one.
type DeadlineRequest struct {
	Timeout string `json:"timeout,omitempty"`
	Extend  string `json:"extend,omitempty"`
}

func (s *Server) postRunDeadline(w http.ResponseWriter, r *http.Request) {
	controller, ok := s.Runner.(DeadlineController)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if !sameOriginWrite(r) {
		http.Error(w, "deadline: cross-origin write rejected", http.StatusForbidden)
		return
	}
	var req DeadlineRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(&req); err != nil {
		http.Error(w, "deadline: invalid body: "+err.Error(), http.StatusBadRequest)
		return
	}
	limit, err := requestedDeadline(controller, r.PathValue("id"), req)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "deadline: "+err.Error(), http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	limit, err = controller.SetDeadline(id, limit)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "deadline: "+err.Error(), http.StatusBadRequest)
		return
	}
	_, remaining, err := controller.Deadline(id)
	if err != nil {
		writeInternalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"runId": id, "limit": limit.String(), "remaining": remaining.String(),
	})
}

func requestedDeadline(c DeadlineController, id string, req DeadlineRequest) (time.Duration, error) {
	switch {
	case req.Timeout != "" && req.Extend != "":
		return 0, fmt.Errorf("set timeout or extend, not both")
	case req.Timeout != "":
		return parsePositiveDuration("timeout", req.Timeout)
	case req.Extend != "":
		extend, err := parsePositiveDuration("extend", req.Extend)
		if err != nil {
			return 0, err
		}
		limit, _, err := c.Deadline(id)
		if err != nil {
			return 0, err
		}
		return limit + extend, nil
	}
	return 0, fmt.Errorf("timeout or extend is required")
}

func parsePositiveDuration(name, value string) (time.Duration, error) {
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration such as 10m", name)
	}
	return parsed, nil
}

// getTimings returns the phase durations recorded for a finished run.
func (s *Server) getTimings(w http.ResponseWriter, r *http.Request) {
	data, err := s.Store.GetArtifact(r.Context(), r.PathValue("id"), "timings.json")
	if err != nil {
		writeStoreError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

func (s *Server) cancelRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.Runner == nil {
		http.Error(w, "serve: no runner configured", http.StatusServiceUnavailable)
		return
	}
	if err := s.Runner.Cancel(r.Context(), id); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"runId": id, "status": "cancelled"})
}

func (s *Server) deleteRun(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.Remove(r.Context(), r.PathValue("id")); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// getReport renders raw run artifacts on demand: formats are views, not data.
func (s *Server) getReport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	run, err := s.Store.Get(r.Context(), id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	raw, err := s.Store.GetArtifact(r.Context(), id, "ginkgo.json")
	if err != nil {
		writeStoreError(w, err)
		return
	}
	stream, err := s.Store.GetArtifact(r.Context(), id, "events.jsonl")
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		writeStoreError(w, err)
		return
	}
	records, err := parseEvents(stream)
	if err != nil {
		fmt.Fprintf(os.Stderr, "serve: report events: %v\n", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	result, err := report.Normalize(run.ID, raw, records)
	if err != nil {
		fmt.Fprintf(os.Stderr, "serve: report normalize: %v\n", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "json"
	}
	if !report.HasFormat(format) {
		http.Error(w, "report: unsupported format "+format, http.StatusBadRequest)
		return
	}
	var templates report.Templates
	if rawTemplates, err := s.Store.GetArtifact(r.Context(), id, report.TemplatesArtifact); err == nil {
		templates, err = report.ParseTemplates(rawTemplates)
		if err != nil {
			writeInternalError(w, err)
			return
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		writeStoreError(w, err)
		return
	}
	data, err := report.RenderWith(format, result, templates)
	if err != nil {
		writeInternalError(w, err)
		return
	}
	w.Header().Set("Content-Type", report.ContentType(format))
	_, _ = w.Write(data)
}

func parseEvents(data []byte) ([]events.Record, error) {
	return events.Parse(data)
}

// runEvents streams persisted events as SSE. Clients can reconnect: the
// artifact is replayed from the start, so no event is lost between polls.
func (s *Server) runEvents(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.Store.Get(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		http.Error(w, "run not found", http.StatusNotFound)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "serve: streaming unsupported", http.StatusInternalServerError)
		return
	}
	if !s.sse.acquire() {
		w.Header().Set("Retry-After", "1")
		http.Error(w, "serve: too many event subscribers", http.StatusServiceUnavailable)
		return
	}
	defer s.sse.release()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")

	idleFor := s.sse.idleTimeout()
	idle := time.NewTimer(idleFor)
	defer idle.Stop()
	resetIdle := func() {
		if !idle.Stop() {
			select {
			case <-idle.C:
			default:
			}
		}
		idle.Reset(idleFor)
	}

	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	sent := 0
	for {
		if data, err := s.Store.GetArtifact(r.Context(), id, "events.jsonl"); err == nil {
			lines, next := completeLines(data, sent)
			if next > sent {
				for _, line := range lines {
					_, _ = fmt.Fprintf(w, "data: %s\n\n", redactEventLine(line))
				}
				sent = next
				flusher.Flush()
				resetIdle()
			}
		}
		run, err := s.Store.Get(r.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			return
		}
		if err == nil && terminal(run.Status) {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-idle.C:
			return
		case <-ticker.C:
		}
	}
}

func completeLines(data []byte, from int) ([]string, int) {
	if from >= len(data) {
		return nil, from
	}
	chunk := data[from:]
	end := bytes.LastIndexByte(chunk, '\n')
	if end < 0 {
		return nil, from
	}
	lines := bytes.Split(chunk[:end], []byte{'\n'})
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if len(line) > 0 {
			out = append(out, string(line))
		}
	}
	return out, from + end + 1
}

var shaPattern = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// resolvedProject names the project a run belongs to before it is stored.
func resolvedProject(r Runner, requested string) (string, error) {
	if resolver, ok := r.(ProjectResolver); ok {
		return resolver.ResolveProject(requested)
	}
	return requested, nil
}

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	names := []string{}
	if lister, ok := s.Runner.(ProjectLister); ok {
		names = lister.Names()
	}
	sort.Strings(names)
	writeJSON(w, http.StatusOK, names)
}

func (s *Server) listProjectRefs(w http.ResponseWriter, r *http.Request) {
	provider, ok := s.Runner.(ProjectRefs)
	if !ok {
		http.NotFound(w, r)
		return
	}
	refs, err := provider.Refs(r.Context(), r.PathValue("p"), r.URL.Query().Get("refresh") == "1")
	if err != nil {
		if errors.Is(err, ErrUnknownProject) {
			http.NotFound(w, r)
			return
		}
		writeInternalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, refs)
}

func validateRef(ref string) error {
	if ref == "" {
		return nil
	}
	_, err := workspace.ParseRef(ref)
	return err
}

func validateRunRequest(req RunRequest) error {
	if err := validateRef(req.Ref); err != nil {
		return err
	}
	switch req.Mode {
	case "", "real", "dry", "scan":
	default:
		return fmt.Errorf("mode must be real, dry or scan")
	}
	if len(req.Filter) > 256 {
		return fmt.Errorf("filter must be at most 256 characters")
	}
	if len(req.IdempotencyKey) > 128 {
		return fmt.Errorf("idempotencyKey must be at most 128 characters")
	}
	// Parallel runs go through the suite-pinned Ginkgo CLI in the runner;
	// --binary runs reject procs > 1 in LocalRunner.
	if req.Procs < 0 {
		return fmt.Errorf("procs must be non-negative")
	}
	if req.Seed < 0 {
		return fmt.Errorf("seed must be non-negative")
	}
	if req.FlakeAttempts < 0 {
		return fmt.Errorf("flakeAttempts must be non-negative")
	}
	return nil
}

func terminal(status string) bool {
	switch status {
	case "passed", "failed", "error", "timed_out", "cancelled":
		return true
	default:
		return false
	}
}

func newRunID() (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "run-" + hex.EncodeToString(raw[:]), nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeInternalError(w http.ResponseWriter, err error) {
	fmt.Fprintf(os.Stderr, "serve: internal error: %v\n", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}

func writeStoreError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	writeInternalError(w, err)
}
