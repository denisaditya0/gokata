// Package dbx is a small wrapper around database/sql for client keyword steps.
// It opens named connections from config and exposes the standard *sql.DB.
package dbx

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/denisaditya0/gokata/config"
)

const defaultPingTimeout = 5 * time.Second

// DB wraps a standard sql.DB.
type DB struct {
	*sql.DB
	name        string
	driver      string
	pingTimeout time.Duration
}

// Open opens a SQL database using a driver name and DSN.
func Open(driver, dsn string) (*DB, error) {
	driver = strings.TrimSpace(driver)
	if driver == "" {
		return nil, fmt.Errorf("dbx: driver is required")
	}
	if strings.TrimSpace(dsn) == "" {
		return nil, fmt.Errorf("dbx: dsn is required")
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		return nil, fmt.Errorf("dbx: open %s: %w", driver, err)
	}
	return &DB{DB: db, driver: driver, pingTimeout: defaultPingTimeout}, nil
}

// OpenConfig opens a named database from config and applies pool settings.
func OpenConfig(cfg *config.Config, name string) (*DB, error) {
	if cfg == nil {
		return nil, fmt.Errorf("dbx: config is required")
	}
	name = strings.TrimSpace(name)
	dbc, ok := cfg.Database[name]
	if !ok {
		return nil, fmt.Errorf("dbx: database %q is not configured", name)
	}
	db, err := Open(dbc.Driver, dbc.DSN)
	if err != nil {
		return nil, err
	}
	db.name = name
	if dbc.MaxOpenConns > 0 {
		db.SetMaxOpenConns(dbc.MaxOpenConns)
	}
	if dbc.MaxIdleConns > 0 {
		db.SetMaxIdleConns(dbc.MaxIdleConns)
	}
	if d, err := time.ParseDuration(dbc.ConnMaxLifetime); err == nil && d > 0 {
		db.SetConnMaxLifetime(d)
	}
	if d, err := time.ParseDuration(dbc.ConnMaxIdleTime); err == nil && d > 0 {
		db.SetConnMaxIdleTime(d)
	}
	if d, err := time.ParseDuration(dbc.PingTimeout); err == nil && d > 0 {
		db.pingTimeout = d
	}
	return db, nil
}

// Ping verifies the connection using the configured ping timeout.
func (db *DB) Ping(ctx context.Context) error {
	if db == nil || db.DB == nil {
		return fmt.Errorf("dbx: database is not open")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := db.pingTimeout
	if timeout <= 0 {
		timeout = defaultPingTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := db.DB.PingContext(ctx); err != nil {
		label := db.driver
		if db.name != "" {
			label = db.name
		}
		return fmt.Errorf("dbx: ping %s: %w", label, err)
	}
	return nil
}
