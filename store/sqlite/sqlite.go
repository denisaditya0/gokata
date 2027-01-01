// Package sqlite stores runs and artifacts in a SQLite database file. It is
// imported by binaries and tests that select the sqlite backend; importing
// store alone stays free of third-party dependencies.
package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/denisaditya0/gokata/store"
	_ "modernc.org/sqlite"
)

// SQLite keeps runs and their artifacts in one database file. It implements
// Store without changing the port shared with the filesystem backend.
type SQLite struct {
	db *sql.DB
}

var _ store.Store = (*SQLite)(nil)

// NewSQLite opens dsn (a file path or ":memory:") and creates the schema.
func NewSQLite(dsn string) (*SQLite, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: sqlite: %w", err)
	}
	// One connection serializes statements; retention stays best-effort under
	// concurrent writes rather than holding a lock across list and delete.
	db.SetMaxOpenConns(1)
	statements := []string{
		"PRAGMA busy_timeout = 5000",
		`CREATE TABLE IF NOT EXISTS runs (
			id TEXT PRIMARY KEY,
			sha TEXT NOT NULL DEFAULT '',
			seed INTEGER NOT NULL DEFAULT 0,
			project TEXT NOT NULL DEFAULT '',
			repo TEXT NOT NULL DEFAULT '',
			ref TEXT NOT NULL DEFAULT '',
			filter TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL,
			labels TEXT NOT NULL DEFAULT '{}'
		)`,
		`CREATE TABLE IF NOT EXISTS artifacts (
			run_id TEXT NOT NULL,
			name TEXT NOT NULL,
			data BLOB NOT NULL,
			PRIMARY KEY (run_id, name)
		)`,
		`CREATE INDEX IF NOT EXISTS runs_created_at_id ON runs(created_at, id)`,
	}
	if dsn != ":memory:" {
		statements = append([]string{"PRAGMA journal_mode = WAL"}, statements...)
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			db.Close()
			return nil, fmt.Errorf("store: sqlite: %w", err)
		}
	}
	if err := ensureColumns(db, []column{
		{"seed", "seed INTEGER NOT NULL DEFAULT 0"},
		{"project", "project TEXT NOT NULL DEFAULT ''"},
		{"repo", "repo TEXT NOT NULL DEFAULT ''"},
		{"ref", "ref TEXT NOT NULL DEFAULT ''"},
		{"filter", "filter TEXT NOT NULL DEFAULT ''"},
	}); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: sqlite: %w", err)
	}
	// The project index needs the migrated column, so it cannot run earlier.
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS runs_project_created_at ON runs(project, created_at, id)`); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: sqlite: %w", err)
	}
	return &SQLite{db: db}, nil
}

type column struct {
	name string
	ddl  string
}

// ensureColumns upgrades databases created by older schemas.
func ensureColumns(db *sql.DB, columns []column) error {
	present := map[string]bool{}
	rows, err := db.Query(`PRAGMA table_info(runs)`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		present[name] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, add := range columns {
		if present[add.name] {
			continue
		}
		if _, err := db.Exec(`ALTER TABLE runs ADD COLUMN ` + add.ddl); err != nil {
			return err
		}
	}
	return nil
}

// Close releases the database handle.
func (s *SQLite) Close() error { return s.db.Close() }

func init() {
	_ = store.RegisterStore("sqlite", func(opts map[string]any) (store.Store, error) {
		dsn, ok := opts["dsn"].(string)
		if !ok || dsn == "" {
			return nil, fmt.Errorf("store: sqlite: plugins.store.dsn must be a non-empty string")
		}
		return NewSQLite(dsn)
	})
}

var (
	idPattern   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	namePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
)

func validRunID(id string) bool {
	return idPattern.MatchString(id) && !windowsReserved(id)
}

func validArtifactName(name string) bool {
	return namePattern.MatchString(name) && name != "." && name != ".." &&
		!strings.HasSuffix(name, ".") && !windowsReserved(name)
}

// windowsReserved rejects device names that would redirect file operations on
// Windows, matching the filesystem backend's validation.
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

func encodeLabels(labels map[string][]string) (string, error) {
	if labels == nil {
		return "{}", nil
	}
	data, err := json.Marshal(labels)
	if err != nil {
		return "", fmt.Errorf("store: encode labels: %w", err)
	}
	return string(data), nil
}

func (s *SQLite) Put(ctx context.Context, run store.Run) error {
	if !validRunID(run.ID) {
		return fmt.Errorf("store: invalid run id %q", run.ID)
	}
	if run.CreatedAt.IsZero() {
		run.CreatedAt = time.Now().UTC()
	}
	if run.UpdatedAt.IsZero() {
		run.UpdatedAt = run.CreatedAt
	}
	labels, err := encodeLabels(run.Labels)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO runs (id, sha, seed, project, repo, ref, filter, status, created_at, updated_at, labels)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			sha=excluded.sha, seed=excluded.seed, project=excluded.project,
			repo=excluded.repo, ref=excluded.ref, filter=excluded.filter,
			status=excluded.status,
			created_at=excluded.created_at, updated_at=excluded.updated_at,
			labels=excluded.labels`,
		run.ID, run.SHA, run.Seed, run.Project, run.Repo, run.Ref, run.Filter,
		run.Status, run.CreatedAt.UnixNano(), run.UpdatedAt.UnixNano(), labels)
	if err != nil {
		return fmt.Errorf("store: put run %s: %w", run.ID, err)
	}
	return ctx.Err()
}

func (s *SQLite) Get(ctx context.Context, id string) (store.Run, error) {
	if !validRunID(id) {
		return store.Run{}, fmt.Errorf("store: invalid run id %q", id)
	}
	run, err := scanRun(s.db.QueryRowContext(ctx, runColumns+` WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return store.Run{}, fmt.Errorf("%w: run %s", store.ErrNotFound, id)
	}
	if err != nil {
		return store.Run{}, fmt.Errorf("store: get run %s: %w", id, err)
	}
	return run, ctx.Err()
}

const runColumns = `SELECT id, sha, seed, status, created_at, updated_at, labels, project, repo, ref, filter FROM runs`

type scanner interface {
	Scan(dest ...any) error
}

func scanRun(row scanner) (store.Run, error) {
	var run store.Run
	var createdAt, updatedAt int64
	var labels, filter string
	if err := row.Scan(&run.ID, &run.SHA, &run.Seed, &run.Status, &createdAt, &updatedAt, &labels,
		&run.Project, &run.Repo, &run.Ref, &filter); err != nil {
		return store.Run{}, err
	}
	run.CreatedAt = time.Unix(0, createdAt).UTC()
	run.UpdatedAt = time.Unix(0, updatedAt).UTC()
	run.Filter = filter
	if labels != "" && labels != "{}" {
		if err := json.Unmarshal([]byte(labels), &run.Labels); err != nil {
			return store.Run{}, err
		}
	}
	return run, nil
}

func (s *SQLite) List(ctx context.Context) ([]store.Run, error) {
	rows, err := s.db.QueryContext(ctx, runColumns+` ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var runs []store.Run
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			// One bad record must not hide every other run (FS parity).
			continue
		}
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return runs, ctx.Err()
}

// ListPage filters, counts and slices in SQL. Label filters need a JSON index
// this schema does not have, so callers fall back to List for those.
func (s *SQLite) ListPage(ctx context.Context, page store.Page) ([]store.Run, int, error) {
	if len(page.Labels) > 0 {
		return nil, 0, fmt.Errorf("%w: label filters", store.ErrUnsupportedPage)
	}
	where, args := pageWhere(page)
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM runs`+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("store: count runs: %w", err)
	}

	query := runColumns + where + ` ORDER BY created_at ASC, id ASC`
	queryArgs := append([]any(nil), args...)
	switch {
	case page.Limit > 0:
		query += ` LIMIT ? OFFSET ?`
		queryArgs = append(queryArgs, page.Limit, page.Offset)
	case page.Offset > 0:
		query += ` LIMIT -1 OFFSET ?`
		queryArgs = append(queryArgs, page.Offset)
	}
	rows, err := s.db.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	runs := []store.Run{}
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			continue
		}
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return runs, total, ctx.Err()
}

// Counts groups by project and status in SQL; an empty project is "default".
func (s *SQLite) Counts(ctx context.Context) (map[string]map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT project, status, COUNT(*) FROM runs GROUP BY project, status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]map[string]int{}
	for rows.Next() {
		var project, status string
		var count int
		if err := rows.Scan(&project, &status, &count); err != nil {
			return nil, err
		}
		if project == "" {
			project = "default"
		}
		if counts[project] == nil {
			counts[project] = map[string]int{}
		}
		counts[project][status] = count
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return counts, ctx.Err()
}

func pageWhere(page store.Page) (string, []any) {
	var clauses []string
	var args []any
	if page.Project != "" {
		clauses = append(clauses, "project = ?")
		args = append(args, page.Project)
	}
	if page.Ref != "" {
		clauses = append(clauses, "ref = ?")
		args = append(args, page.Ref)
	}
	if len(page.Statuses) > 0 {
		clauses = append(clauses, "status IN ("+strings.TrimSuffix(strings.Repeat("?,", len(page.Statuses)), ",")+")")
		for _, status := range page.Statuses {
			args = append(args, status)
		}
	}
	if len(clauses) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

func (s *SQLite) Remove(ctx context.Context, id string) error {
	if !validRunID(id) {
		return fmt.Errorf("store: invalid run id %q", id)
	}
	wrapped := func(err error) error { return fmt.Errorf("store: remove run %s: %w", id, err) }
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return wrapped(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM runs WHERE id = ?`, id); err != nil {
		return wrapped(err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM artifacts WHERE run_id = ?`, id); err != nil {
		return wrapped(err)
	}
	if err := tx.Commit(); err != nil {
		return wrapped(err)
	}
	return ctx.Err()
}

func (s *SQLite) PutArtifact(ctx context.Context, id, name string, data []byte) error {
	if !validRunID(id) {
		return fmt.Errorf("store: invalid run id %q", id)
	}
	if !validArtifactName(name) {
		return fmt.Errorf("store: invalid artifact name %q", name)
	}
	if err := store.CheckArtifactSize(id, name, int64(len(data))); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO artifacts (run_id, name, data) VALUES (?, ?, ?)
		ON CONFLICT(run_id, name) DO UPDATE SET data=excluded.data`, id, name, data)
	if err != nil {
		return fmt.Errorf("store: put artifact %s/%s: %w", id, name, err)
	}
	return ctx.Err()
}

func (s *SQLite) GetArtifact(ctx context.Context, id, name string) ([]byte, error) {
	if !validRunID(id) {
		return nil, fmt.Errorf("store: invalid run id %q", id)
	}
	if !validArtifactName(name) {
		return nil, fmt.Errorf("store: invalid artifact name %q", name)
	}
	var data []byte
	err := s.db.QueryRowContext(ctx,
		`SELECT data FROM artifacts WHERE run_id = ? AND name = ? AND length(data) <= ?`,
		id, name, store.MaxArtifactBytes).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		var size int64
		sizeErr := s.db.QueryRowContext(ctx,
			`SELECT length(data) FROM artifacts WHERE run_id = ? AND name = ?`, id, name).Scan(&size)
		if errors.Is(sizeErr, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: artifact %s/%s", store.ErrNotFound, id, name)
		}
		if sizeErr != nil {
			return nil, fmt.Errorf("store: get artifact %s/%s: %w", id, name, sizeErr)
		}
		return nil, store.CheckArtifactSize(id, name, size)
	}
	if err != nil {
		return nil, fmt.Errorf("store: get artifact %s/%s: %w", id, name, err)
	}
	return data, ctx.Err()
}

func (s *SQLite) Retain(ctx context.Context, policy store.Policy) (int, error) {
	if policy.MaxRuns < 0 || policy.MaxAge < 0 {
		return 0, errors.New("store: negative retention policy")
	}
	runs, err := s.List(ctx)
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
		var kept []store.Run
		for _, run := range runs {
			if !remove[run.ID] {
				kept = append(kept, run)
			}
		}
		for i := 0; i < len(kept)-policy.MaxRuns; i++ {
			remove[kept[i].ID] = true
		}
	}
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
		if err := s.Remove(ctx, id); err != nil {
			return deleted, fmt.Errorf("store: retain %s: %w", id, err)
		}
		deleted++
	}
	return deleted, nil
}
