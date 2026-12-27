package request

import (
	"database/sql"
	"strings"
	"testing"
)

func TestBuildPositional(t *testing.T) {
	q, args, err := New("SELECT * FROM users WHERE id = ?").Arg(7).Arg("x").Build()
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if q != "SELECT * FROM users WHERE id = ?" || len(args) != 2 || args[0] != 7 || args[1] != "x" {
		t.Fatalf("build = %q %v", q, args)
	}
}

func TestBuildArgsReplaces(t *testing.T) {
	_, args, err := New("SELECT 1").Arg(1).Args(2, 3).Build()
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if len(args) != 2 || args[0] != 2 || args[1] != 3 {
		t.Fatalf("args = %v", args)
	}
}

func TestBuildNamed(t *testing.T) {
	_, args, err := New("SELECT :id").Named(":id", 42).Build()
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	named, ok := args[0].(sql.NamedArg)
	if !ok || named.Name != "id" || named.Value != 42 {
		t.Fatalf("args = %v", args)
	}
}

func TestBuildValidation(t *testing.T) {
	cases := []struct {
		name string
		req  *Request
		want string
	}{
		{"empty query", New("   "), "query is required"},
		{"empty named", New("SELECT :x").Named("", 1), "requires a name"},
		{"mixed args", New("SELECT 1").Arg(1).Named("x", 2), "cannot mix"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := tc.req.Build()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestMode(t *testing.T) {
	r := New("DELETE FROM users")
	if r.IsExec() {
		t.Fatal("default should return rows")
	}
	if !r.Exec().IsExec() {
		t.Fatal("Exec should mark exec-only")
	}
	if r.Query().IsExec() {
		t.Fatal("Query should clear exec-only")
	}
}
