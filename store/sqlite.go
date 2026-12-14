package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	_ "modernc.org/sqlite"
)

// SQLite keeps runs and their artifacts in one database file. It implements
// Store without changing the port shared with the filesystem backend.
type SQLite struct {
	db *sql.DB
}

var _ Store = (*SQLite)(nil)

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
	return &SQLite{db: db}, nil
}

// Close releases the database handle.
func (s *SQLite) Close() error { return s.db.Close() }

func (s *SQLite) Put(ctx context.Context, run Run) error {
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
		INSERT INTO runs (id, sha, status, created_at, updated_at, labels)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			sha=excluded.sha, status=excluded.status,
			created_at=excluded.created_at, updated_at=excluded.updated_at,
			labels=excluded.labels`,
		run.ID, run.SHA, run.Status, run.CreatedAt.UnixNano(), run.UpdatedAt.UnixNano(), labels)
	if err != nil {
		return fmt.Errorf("store: put run %s: %w", run.ID, err)
	}
	return ctx.Err()
}

func (s *SQLite) Get(ctx context.Context, id string) (Run, error) {
	if !validRunID(id) {
		return Run{}, fmt.Errorf("store: invalid run id %q", id)
	}
	run, err := scanRun(s.db.QueryRowContext(ctx, runColumns+` WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Run{}, fmt.Errorf("%w: run %s", ErrNotFound, id)
	}
	if err != nil {
		return Run{}, fmt.Errorf("store: get run %s: %w", id, err)
	}
	return run, ctx.Err()
}

const runColumns = `SELECT id, sha, status, created_at, updated_at, labels FROM runs`

type scanner interface {
	Scan(dest ...any) error
}

func scanRun(row scanner) (Run, error) {
	var run Run
	var createdAt, updatedAt int64
	var labels string
	if err := row.Scan(&run.ID, &run.SHA, &run.Status, &createdAt, &updatedAt, &labels); err != nil {
		return Run{}, err
	}
	run.CreatedAt = time.Unix(0, createdAt).UTC()
	run.UpdatedAt = time.Unix(0, updatedAt).UTC()
	if labels != "" && labels != "{}" {
		if err := json.Unmarshal([]byte(labels), &run.Labels); err != nil {
			return Run{}, err
		}
	}
	return run, nil
}

func (s *SQLite) List(ctx context.Context) ([]Run, error) {
	rows, err := s.db.QueryContext(ctx, runColumns+` ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var runs []Run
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
	err := s.db.QueryRowContext(ctx, `SELECT data FROM artifacts WHERE run_id = ? AND name = ?`, id, name).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: artifact %s/%s", ErrNotFound, id, name)
	}
	if err != nil {
		return nil, fmt.Errorf("store: get artifact %s/%s: %w", id, name, err)
	}
	return data, ctx.Err()
}

func (s *SQLite) Retain(ctx context.Context, policy Policy) (int, error) {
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
		var kept []Run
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

func validRunID(id string) bool {
	return idPattern.MatchString(id) && !windowsReserved(id)
}

func validArtifactName(name string) bool {
	return namePattern.MatchString(name) && name != "." && name != ".." && !windowsReserved(name)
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
