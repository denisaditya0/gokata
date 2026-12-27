package dbx

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"sync/atomic"
	"testing"

	"github.com/denisaditya0/gokata/config"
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

var _ driver.Conn = fakeConn{}
var _ io.Closer = fakeConn{}
