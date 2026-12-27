package dbx

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/dbx/request"
)

type fakeDriver struct{}
type fakeConn struct{}

func (fakeDriver) Open(name string) (driver.Conn, error) {
	if name == "bad" {
		return nil, errors.New("bad dsn")
	}
	return fakeConn{}, nil
}
func (fakeConn) Prepare(query string) (driver.Stmt, error) { return nil, errors.New("not implemented") }
func (fakeConn) Close() error                              { return nil }
func (fakeConn) Begin() (driver.Tx, error)                 { return nil, errors.New("not implemented") }

func (fakeConn) Ping(ctx context.Context) error { return nil }

type fakeRows struct {
	columns []string
	data    [][]driver.Value
	index   int
}

func (r *fakeRows) Columns() []string { return r.columns }
func (r *fakeRows) Close() error      { return nil }
func (r *fakeRows) Next(dest []driver.Value) error {
	if r.index >= len(r.data) {
		return io.EOF
	}
	copy(dest, r.data[r.index])
	r.index++
	return nil
}

var (
	execMu    sync.Mutex
	lastQuery string
	lastArgs  []driver.NamedValue
)

func (fakeConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	execMu.Lock()
	lastQuery, lastArgs = query, args
	execMu.Unlock()
	if strings.Contains(query, "FAIL") {
		return nil, errors.New("query failed")
	}
	return &fakeRows{
		columns: []string{"id", "name"},
		data:    [][]driver.Value{{int64(1), []byte("alice")}, {int64(2), []byte("bob")}},
	}, nil
}

func (fakeConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	execMu.Lock()
	lastQuery, lastArgs = query, args
	execMu.Unlock()
	if strings.Contains(query, "FAIL") {
		return nil, errors.New("exec failed")
	}
	return driver.RowsAffected(2), nil
}

var fakeDriverName = func() string {
	name := "gokata-fake-" + fmtInt(atomic.AddInt64(&driverSeq, 1))
	sql.Register(name, fakeDriver{})
	return name
}()

var driverSeq int64

func fmtInt(v int64) string { return fmtIntRec(v) }
func fmtIntRec(v int64) string {
	if v < 10 {
		return string(rune('0' + v))
	}
	return fmtIntRec(v/10) + string(rune('0'+v%10))
}

func TestOpenAndPing(t *testing.T) {
	db, err := Open(fakeDriverName, "ok")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	if err := db.Ping(context.Background()); err != nil {
		t.Fatalf("ping: %v", err)
	}
}

func TestOpenValidation(t *testing.T) {
	if _, err := Open("", "dsn"); err == nil {
		t.Fatal("expected driver error")
	}
	if _, err := Open("postgres", ""); err == nil {
		t.Fatal("expected dsn error")
	}
}

func TestOpenConfig(t *testing.T) {
	cfg := &config.Config{
		Database: map[string]config.DatabaseConfig{
			"billing": {Driver: fakeDriverName, DSN: "ok"},
		},
	}
	db, err := OpenConfig(cfg, "billing")
	if err != nil {
		t.Fatalf("open config: %v", err)
	}
	defer db.Close()
	if db.name != "billing" {
		t.Fatalf("name = %q, want billing", db.name)
	}
}

func TestOpenConfigMissing(t *testing.T) {
	cfg := &config.Config{Database: map[string]config.DatabaseConfig{}}
	_, err := OpenConfig(cfg, "missing")
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestExecuteQuery(t *testing.T) {
	db, err := Open(fakeDriverName, "ok")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	req := request.New("SELECT id, name FROM users WHERE id = ?").Arg(3)
	resp, err := db.Execute(context.Background(), req)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if resp.Count() != 2 {
		t.Fatalf("count = %d, want 2", resp.Count())
	}
	var users []struct {
		ID   int64  `db:"id"`
		Name string `db:"name"`
	}
	if err := resp.DecodeAll(&users); err != nil {
		t.Fatalf("decode all: %v", err)
	}
	if len(users) != 2 || users[0].Name != "alice" || users[1].ID != 2 {
		t.Fatalf("users = %+v", users)
	}
	execMu.Lock()
	gotQuery, gotArgs := lastQuery, lastArgs
	execMu.Unlock()
	if gotQuery != "SELECT id, name FROM users WHERE id = ?" || len(gotArgs) != 1 || gotArgs[0].Value != int64(3) {
		t.Fatalf("driver got %q %v", gotQuery, gotArgs)
	}
}

func TestExecuteExec(t *testing.T) {
	db, err := Open(fakeDriverName, "ok")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	resp, err := db.Execute(context.Background(), request.New("DELETE FROM users").Exec().Arg(1))
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if resp.Count() != 2 || resp.RowsAffected != 2 {
		t.Fatalf("exec response = %+v", resp)
	}
}

func TestExecuteErrors(t *testing.T) {
	db, err := Open(fakeDriverName, "ok")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	var nilDB *DB
	if _, err := nilDB.Execute(context.Background(), request.New("SELECT 1")); err == nil {
		t.Fatal("expected nil db error")
	}
	if _, err := db.Execute(context.Background(), nil); err == nil {
		t.Fatal("expected nil request error")
	}
	if _, err := db.Execute(context.Background(), request.New("  ")); err == nil {
		t.Fatal("expected build error")
	}
	if resp, err := db.Execute(context.Background(), request.New("FAIL")); err == nil || resp == nil || resp.Error == nil {
		t.Fatalf("expected query error with response, got %v %v", resp, err)
	}
	if resp, err := db.Execute(context.Background(), request.New("FAIL").Exec()); err == nil || resp == nil || resp.Error == nil {
		t.Fatalf("expected exec error with response, got %v %v", resp, err)
	}
}

var _ driver.Conn = fakeConn{}
var _ driver.QueryerContext = fakeConn{}
var _ driver.ExecerContext = fakeConn{}
var _ io.Closer = fakeConn{}
