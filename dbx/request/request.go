// Package request builds SQL statements for dbx. It performs no I/O.
package request

import (
	"database/sql"
	"fmt"
	"strings"
)

type mode int

const (
	modeRows mode = iota
	modeExec
)

// Request configures one SQL statement. Chain calls configure it; Build
// returns the query text and arguments.
type Request struct {
	query string
	args  []any
	mode  mode
}

// New starts a statement for query. Statements return rows by default; call
// Exec for statements that only report RowsAffected and LastInsertId.
func New(query string) *Request {
	return &Request{query: query}
}

// Args sets positional arguments, replacing earlier ones.
func (r *Request) Args(args ...any) *Request {
	r.args = append([]any(nil), args...)
	return r
}

// Arg appends one positional argument.
func (r *Request) Arg(arg any) *Request {
	r.args = append(r.args, arg)
	return r
}

// Named appends a named argument. A leading colon on name is optional.
func (r *Request) Named(name string, value any) *Request {
	name = strings.TrimPrefix(name, ":")
	r.args = append(r.args, sql.Named(name, value))
	return r
}

// Exec marks the statement as exec-only (no result rows).
func (r *Request) Exec() *Request {
	r.mode = modeExec
	return r
}

// Query marks the statement as returning rows (the default).
func (r *Request) Query() *Request {
	r.mode = modeRows
	return r
}

// IsExec reports whether the statement was marked exec-only.
func (r *Request) IsExec() bool { return r.mode == modeExec }

// Build validates the statement and returns its query text and arguments.
func (r *Request) Build() (string, []any, error) {
	if strings.TrimSpace(r.query) == "" {
		return "", nil, fmt.Errorf("request: query is required")
	}
	positional, named := 0, 0
	for _, arg := range r.args {
		if n, ok := arg.(sql.NamedArg); ok {
			if strings.TrimSpace(n.Name) == "" {
				return "", nil, fmt.Errorf("request: named argument requires a name")
			}
			named++
			continue
		}
		positional++
	}
	if positional > 0 && named > 0 {
		return "", nil, fmt.Errorf("request: cannot mix positional and named arguments")
	}
	args := append([]any(nil), r.args...)
	return r.query, args, nil
}
