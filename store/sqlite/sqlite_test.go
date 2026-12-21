package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/denisaditya0/gokata/store"
)

func runContract(t *testing.T, newStore func(*testing.T) store.Store) {
	t.Helper()
	ctx := context.Background()
	s := newStore(t)
	if closer, ok := s.(interface{ Close() error }); ok {
		defer closer.Close()
	}

	older := store.Run{ID: "run-a", Project: "core", Repo: "https://host/suite", Ref: "main", Seed: 99, Status: "passed", CreatedAt: time.Now().Add(-time.Hour), Labels: map[string][]string{"stage": {"sit"}}}
	newer := store.Run{ID: "run-b", Status: "failed", CreatedAt: time.Now()}
	for _, run := range []store.Run{newer, older} {
		if err := s.Put(ctx, run); err != nil {
			t.Fatalf("Put(%s): %v", run.ID, err)
		}
	}
	got, err := s.Get(ctx, "run-a")
	if err != nil || got.Status != "passed" || got.Seed != 99 || got.Labels["stage"][0] != "sit" {
		t.Fatalf("Get(run-a) = %+v, %v", got, err)
	}
	if got.Project != "core" || got.Repo != "https://host/suite" || got.Ref != "main" {
		t.Errorf("identity = %q/%q/%q", got.Project, got.Repo, got.Ref)
	}
	runs, err := s.List(ctx)
	if err != nil || len(runs) != 2 || runs[0].ID != "run-a" || runs[1].ID != "run-b" {
		t.Fatalf("List = %+v, %v (want oldest first)", runs, err)
	}
	updated := older
	updated.Status = "cancelled"
	if err := s.Put(ctx, updated); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Get(ctx, "run-a")
	if got.Status != "cancelled" || got.Seed != 99 || !got.CreatedAt.Equal(older.CreatedAt) {
		t.Errorf("re-Put did not replace the record: %+v", got)
	}

	if err := s.PutArtifact(ctx, "run-a", "ginkgo.json", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	data, err := s.GetArtifact(ctx, "run-a", "ginkgo.json")
	if err != nil || string(data) != "{}" {
		t.Fatalf("GetArtifact = %q, %v", data, err)
	}
	if _, err := s.GetArtifact(ctx, "run-a", "absent.json"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("missing artifact: %v", err)
	}
	if _, err := s.Get(ctx, "absent"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("missing run: %v", err)
	}
	if err := s.PutArtifact(ctx, "run-b", "../escape", []byte("x")); err == nil {
		t.Error("traversal artifact name accepted")
	}
	if err := s.PutArtifact(ctx, "run-b", "trailing.", []byte("x")); err == nil {
		t.Error("trailing-dot artifact name accepted")
	}
	if err := s.Put(ctx, store.Run{ID: "../escape"}); err == nil {
		t.Error("traversal run id accepted")
	}

	if removed, err := s.Retain(ctx, store.Policy{MaxRuns: 1}); err != nil || removed != 1 {
		t.Fatalf("Retain = %d, %v", removed, err)
	}
	runs, _ = s.List(ctx)
	if len(runs) != 1 || runs[0].ID != "run-b" {
		t.Errorf("after Retain: %+v", runs)
	}
	if err := s.Remove(ctx, "run-b"); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(ctx, "run-b"); err != nil {
		t.Errorf("Remove must be idempotent: %v", err)
	}
	if _, err := s.Retain(ctx, store.Policy{MaxRuns: -1}); err == nil {
		t.Error("negative policy accepted")
	}
}

func TestSQLiteContract(t *testing.T) {
	runContract(t, func(t *testing.T) store.Store {
		db, err := NewSQLite(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		return db
	})
}

func TestSQLiteReopensFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runs.db")
	first, err := NewSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := first.Put(ctx, store.Run{ID: "run-1", Status: "passed"}); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := NewSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	run, err := second.Get(ctx, "run-1")
	if err != nil || run.Status != "passed" {
		t.Fatalf("reopened run = %+v, %v", run, err)
	}
}

func TestSQLiteMigratesLegacyRunsTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`CREATE TABLE runs (
		id TEXT PRIMARY KEY,
		sha TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL,
		labels TEXT NOT NULL DEFAULT '{}'
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`INSERT INTO runs (id, sha, status, created_at, updated_at, labels)
		VALUES ('run-old', '', 'passed', 1, 1, '{}')`); err != nil {
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := NewSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	run, err := db.Get(ctx, "run-old")
	if err != nil || run.Seed != 0 || run.Status != "passed" {
		t.Fatalf("legacy run = %+v, %v", run, err)
	}
	if run.Project != "" || run.Repo != "" || run.Ref != "" {
		t.Errorf("legacy run gained identity = %+v", run)
	}
	run.Seed = 123
	run.Project, run.Repo, run.Ref = "legacy", "https://host/suite", "main"
	if err := db.Put(ctx, run); err != nil {
		t.Fatal(err)
	}
	run, err = db.Get(ctx, "run-old")
	if err != nil || run.Seed != 123 {
		t.Fatalf("migrated run = %+v, %v", run, err)
	}
	if run.Project != "legacy" || run.Repo != "https://host/suite" || run.Ref != "main" {
		t.Errorf("migrated identity = %q/%q/%q", run.Project, run.Repo, run.Ref)
	}
}

func TestSQLiteListPageAndCounts(t *testing.T) {
	ctx := context.Background()
	db, err := NewSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	runs := []store.Run{
		{ID: "run-01", Project: "core", Ref: "main", Status: "passed", CreatedAt: base},
		{ID: "run-02", Ref: "dev", Status: "failed", CreatedAt: base.Add(time.Minute)},
		{ID: "run-03", Project: "web", Ref: "main", Status: "error", CreatedAt: base.Add(2 * time.Minute)},
		{ID: "run-04", Project: "core", Ref: "dev", Status: "passed", CreatedAt: base.Add(3 * time.Minute)},
		{ID: "run-05", Ref: "main", Status: "failed", CreatedAt: base.Add(4 * time.Minute)},
		{ID: "run-06", Project: "web", Ref: "dev", Status: "passed", CreatedAt: base.Add(5 * time.Minute)},
	}
	for _, run := range runs {
		if err := db.Put(ctx, run); err != nil {
			t.Fatal(err)
		}
	}
	all, err := db.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pages := []store.Page{
		{},
		{Limit: 2},
		{Limit: 2, Offset: 2},
		{Limit: 2, Offset: 100},
		{Project: "core"},
		{Statuses: []string{"failed", "error"}},
		{Ref: "main", Limit: 1, Offset: 1},
	}
	for i, page := range pages {
		got, total, err := db.ListPage(ctx, page)
		if err != nil {
			t.Fatalf("page %d: %v", i, err)
		}
		want, wantTotal := page.Slice(page.Filter(all))
		if total != wantTotal || len(got) != len(want) {
			t.Fatalf("page %d: got %d/%d, want %d/%d", i, len(got), total, len(want), wantTotal)
		}
		for j := range got {
			if got[j].ID != want[j].ID {
				t.Fatalf("page %d: [%d] = %s, want %s", i, j, got[j].ID, want[j].ID)
			}
		}
	}

	if _, _, err := db.ListPage(ctx, store.Page{Labels: []store.LabelFilter{{Namespace: "stage", Value: "sit"}}}); !errors.Is(err, store.ErrUnsupportedPage) {
		t.Errorf("label page error = %v, want ErrUnsupportedPage", err)
	}

	counts, err := db.Counts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string]int{
		"core":    {"passed": 2},
		"default": {"failed": 2},
		"web":     {"error": 1, "passed": 1},
	}
	if !reflect.DeepEqual(counts, want) {
		t.Errorf("Counts = %v, want %v", counts, want)
	}
}

func TestSQLiteRetainRemovesArtifacts(t *testing.T) {
	db, err := NewSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	now := time.Now().UTC()
	if err := db.Put(ctx, store.Run{ID: "run-1", Status: "passed", CreatedAt: now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := db.Put(ctx, store.Run{ID: "run-2", Status: "passed", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.PutArtifact(ctx, "run-1", "ginkgo.json", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	removed, err := db.Retain(ctx, store.Policy{MaxRuns: 1})
	if err != nil || removed != 1 {
		t.Fatalf("Retain = %d, %v", removed, err)
	}
	if _, err := db.GetArtifact(ctx, "run-1", "ginkgo.json"); err == nil {
		t.Error("artifact survived removal of its run")
	}
}

func TestSQLiteGetArtifactRejectsOversizedStoredBlob(t *testing.T) {
	db, err := NewSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := db.Put(ctx, store.Run{ID: "run-1", Status: "passed"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.ExecContext(ctx,
		`INSERT INTO artifacts (run_id, name, data) VALUES (?, ?, zeroblob(?))`,
		"run-1", "oversized", store.MaxArtifactBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetArtifact(ctx, "run-1", "oversized"); err == nil || !strings.Contains(err.Error(), "max") {
		t.Fatalf("GetArtifact oversized = %v, want cap error", err)
	}
	if _, err := db.GetArtifact(ctx, "run-1", "missing"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("GetArtifact missing = %v, want not found", err)
	}
}

func TestFromConfigSelectsSQLite(t *testing.T) {
	st, err := store.FromConfig(map[string]map[string]any{
		"store": {"type": "sqlite", "dsn": ":memory:"},
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	db, ok := st.(*SQLite)
	if !ok {
		t.Fatalf("store = %T, want *SQLite", st)
	}
	db.Close()
}

func TestFromConfigRejectsNonStringSQLiteDSN(t *testing.T) {
	_, err := store.FromConfig(map[string]map[string]any{
		"store": {"type": "sqlite", "dsn": 123},
	}, "")
	if err == nil || !strings.Contains(err.Error(), "dsn must be a non-empty string") {
		t.Fatalf("error = %v", err)
	}
}
