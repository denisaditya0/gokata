package serve

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/suite"
)

// pageCountStore records whether serve took the store-native page path.
type pageCountStore struct {
	store.Store
	listCalls, pageCalls int
	rejectPage           bool
}

func (s *pageCountStore) List(ctx context.Context) ([]store.Run, error) {
	s.listCalls++
	return s.Store.List(ctx)
}

func (s *pageCountStore) ListPage(ctx context.Context, page store.Page) ([]store.Run, int, error) {
	s.pageCalls++
	if s.rejectPage {
		return nil, 0, store.ErrUnsupportedPage
	}
	all, err := s.Store.List(ctx)
	if err != nil {
		return nil, 0, err
	}
	window, total := page.Slice(page.Filter(all))
	return window, total, nil
}

// listCountStore is a plugin: Store only, no optional paging/counter methods.
type listCountStore struct {
	store.Store
	listCalls int
}

func (s *listCountStore) List(ctx context.Context) ([]store.Run, error) {
	s.listCalls++
	return s.Store.List(ctx)
}

type counterStore struct {
	store.Store
	listCalls int
	counts    map[string]map[string]int
}

func (s *counterStore) List(ctx context.Context) ([]store.Run, error) {
	s.listCalls++
	return s.Store.List(ctx)
}

func (s *counterStore) Counts(context.Context) (map[string]map[string]int, error) {
	return s.counts, nil
}

func seedServeRuns(t *testing.T) (*store.FS, []store.Run) {
	t.Helper()
	fs, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	runs := []store.Run{
		{ID: "run-1", Project: "core", Ref: "main", Status: "passed", CreatedAt: base, Labels: map[string][]string{"stage": {"sit"}}},
		{ID: "run-2", Project: "web", Ref: "dev", Status: "failed", CreatedAt: base.Add(time.Minute)},
		{ID: "run-3", Project: "core", Ref: "main", Status: "failed", CreatedAt: base.Add(2 * time.Minute), Labels: map[string][]string{"stage": {"sit"}}},
		{ID: "run-4", Status: "passed", CreatedAt: base.Add(3 * time.Minute)},
	}
	for _, run := range runs {
		if err := fs.Put(context.Background(), run); err != nil {
			t.Fatal(err)
		}
	}
	return fs, runs
}

func runsBody(t *testing.T, rec *httptest.ResponseRecorder) []store.Run {
	t.Helper()
	var runs []store.Run
	if err := json.Unmarshal(rec.Body.Bytes(), &runs); err != nil {
		t.Fatalf("decode runs: %v (%s)", err, rec.Body.String())
	}
	return runs
}

func TestListRunsUsesPagedStore(t *testing.T) {
	fs, seeded := seedServeRuns(t)
	st := &pageCountStore{Store: fs}
	s := New(st, suite.Model{})

	rec := request(t, s.Handler(), "GET", "/v1/runs?limit=2&offset=1", "")
	if rec.Code != 200 {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if st.pageCalls != 1 || st.listCalls != 0 {
		t.Errorf("pageCalls = %d, listCalls = %d; want 1/0", st.pageCalls, st.listCalls)
	}
	if got := rec.Header().Get("X-Total-Count"); got != strconv.Itoa(len(seeded)) {
		t.Errorf("X-Total-Count = %q, want %d", got, len(seeded))
	}
	page := runsBody(t, rec)
	if len(page) != 2 || page[0].ID != seeded[1].ID || page[1].ID != seeded[2].ID {
		t.Fatalf("page = %+v", page)
	}
}

func TestListRunsFallsBackForLabelsPluginsAndUnsupportedPages(t *testing.T) {
	fs, _ := seedServeRuns(t)

	// Label filters keep the List path even when the store can page.
	paged := &pageCountStore{Store: fs}
	s := New(paged, suite.Model{})
	rec := request(t, s.Handler(), "GET", "/v1/runs?label=stage:sit", "")
	if rec.Code != 200 || paged.pageCalls != 0 || paged.listCalls != 1 {
		t.Errorf("labels: status %d, pageCalls %d, listCalls %d", rec.Code, paged.pageCalls, paged.listCalls)
	}
	if runs := runsBody(t, rec); len(runs) != 2 {
		t.Errorf("label page = %+v, want 2 runs", runs)
	}

	// A plugin store without the optional interface uses List.
	plain := &listCountStore{Store: fs}
	s = New(plain, suite.Model{})
	rec = request(t, s.Handler(), "GET", "/v1/runs?limit=1", "")
	if rec.Code != 200 || plain.listCalls != 1 {
		t.Errorf("plugin: status %d, listCalls %d", rec.Code, plain.listCalls)
	}

	// A backend that refuses a page filter falls back instead of failing.
	refusing := &pageCountStore{Store: fs, rejectPage: true}
	s = New(refusing, suite.Model{})
	rec = request(t, s.Handler(), "GET", "/v1/runs?limit=1", "")
	if rec.Code != 200 || refusing.listCalls != 1 || refusing.pageCalls != 1 {
		t.Errorf("refused page: status %d, pageCalls %d, listCalls %d", rec.Code, refusing.pageCalls, refusing.listCalls)
	}
	if runs := runsBody(t, rec); len(runs) != 1 {
		t.Errorf("fallback page = %+v, want 1 run", runs)
	}
}

func TestMetricsUsesCounterStore(t *testing.T) {
	fs, _ := seedServeRuns(t)
	st := &counterStore{
		Store:  fs,
		counts: map[string]map[string]int{"core": {"passed": 1, "failed": 1}},
	}
	s := New(st, suite.Model{})

	rec := request(t, s.Handler(), "GET", "/metrics", "")
	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `gokata_runs{project="core",status="passed"} 1`) {
		t.Errorf("metrics body:\n%s", rec.Body.String())
	}
	if st.listCalls != 0 {
		t.Errorf("List called %d times; counters should be used", st.listCalls)
	}
}

func TestMetricsCachesListFallback(t *testing.T) {
	fs, _ := seedServeRuns(t)
	st := &listCountStore{Store: fs}
	s := New(st, suite.Model{})

	now := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	request(t, s.Handler(), "GET", "/metrics", "")
	request(t, s.Handler(), "GET", "/metrics", "")
	if st.listCalls != 1 {
		t.Fatalf("List calls in the cache window = %d, want 1", st.listCalls)
	}

	now = now.Add(metricsCacheTTL + time.Second)
	request(t, s.Handler(), "GET", "/metrics", "")
	if st.listCalls != 2 {
		t.Errorf("List calls after TTL = %d, want 2", st.listCalls)
	}
}
