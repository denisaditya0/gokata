package validate

import (
	"testing"

	"github.com/denisaditya0/gokata/dbx/response"
)

func TestEqual(t *testing.T) {
	r := record(t)
	Equal(7, 7)
	c := lastCheck(t, r)
	if c.Kind != "equal" || c.Expected != 7 || c.Actual != 7 {
		t.Errorf("check = %+v", c)
	}
	mustFail(t, func() { Equal(7, 8) })
}

func TestExists(t *testing.T) {
	r := record(t)
	Exists(map[string]any{"id": 1})
	c := lastCheck(t, r)
	if c.Kind != "exists" || c.Actual == nil {
		t.Errorf("check = %+v", c)
	}
	mustFail(t, func() { Exists(nil) })
}

func TestNotEmpty(t *testing.T) {
	r := record(t)
	NotEmpty([]int{1, 2})
	c := lastCheck(t, r)
	if c.Kind != "not-empty" {
		t.Errorf("check = %+v", c)
	}
	mustFail(t, func() { NotEmpty([]int{}) })
	mustFail(t, func() { NotEmpty(nil) })
}

func TestGreaterThan(t *testing.T) {
	r := record(t)
	GreaterThan(int64(5), 2)
	c := lastCheck(t, r)
	if c.Kind != "gt" || c.Expected != 2.0 {
		t.Errorf("check = %+v", c)
	}
	mustFail(t, func() { GreaterThan("nope", 2) })
	mustFail(t, func() { GreaterThan(1, 2) })
}

func TestLen(t *testing.T) {
	r := record(t)
	Len([]string{"a", "b"}, 2)
	c := lastCheck(t, r)
	if c.Kind != "length" || c.Actual != 2 {
		t.Errorf("check = %+v", c)
	}
	mustFail(t, func() { Len(42, 2) })
	mustFail(t, func() { Len("a", 2) })
}

func TestJSONSchema(t *testing.T) {
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"id": map[string]any{"type": "integer"},
		},
		"required": []any{"id"},
	}
	record(t)
	JSONSchema(map[string]any{"id": 7}, schema)
	mustFail(t, func() { JSONSchema(map[string]any{"id": "seven"}, schema) })
	mustFail(t, func() { JSONSchema(map[string]any{"id": 7}, map[string]any{"type": "nope"}) })
}

func TestFieldAndFieldExists(t *testing.T) {
	type item struct {
		ID   int64  `json:"id"`
		Name string `json:"full_name"`
	}
	r := record(t)
	Field(map[string]any{"id": 7, "full_name": "alice"}, "full_name", "alice")
	Field(item{ID: 7, Name: "alice"}, "id", int64(7))
	FieldExists(item{ID: 7}, "full_name")
	if len(r.checks) != 3 || r.checks[0].Kind != "field" {
		t.Fatalf("checks = %+v", r.checks)
	}
	mustFail(t, func() { Field(map[string]any{"id": 7}, "name", "alice") })
	mustFail(t, func() { Field(map[string]any{"id": 7}, "id", 8) })
	mustFail(t, func() { FieldExists(nil, "id") })
}

func TestMatches(t *testing.T) {
	record(t)
	Matches(
		map[string]any{"id": int64(7), "name": "alice", "extra": true},
		map[string]any{"id": int64(7), "name": "alice"},
	)
	type expected struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	Matches(map[string]any{"id": int64(8), "name": "bob", "extra": 1}, expected{ID: 8, Name: "bob"})
	Matches([]int{1, 2, 3}, []int{1, 2, 3})
	mustFail(t, func() { Matches(map[string]any{"id": 7}, map[string]any{"id": 8}) })
	mustFail(t, func() { Matches(map[string]any{"id": 7}, map[string]any{"name": "alice"}) })
	mustFail(t, func() { Matches([]int{1, 2}, []int{1}) })
	mustFail(t, func() { Matches(7, map[string]any{"id": 7}) })
}

func TestDatabaseResultWithGenericAssertions(t *testing.T) {
	rows := []map[string]any{
		{"id": int64(7), "name": "alice"},
		{"id": int64(8), "name": "bob"},
	}
	resp := response.New([]string{"id", "name"}, rows, 0, 0, 0)
	r := record(t)
	Len(resp.Rows, 2)
	Field(resp.Rows[0], "name", "alice")
	Matches(resp.Rows[1], map[string]any{"id": int64(8), "name": "bob"})
	GreaterThan(resp.Rows[1]["id"], 5)
	if len(r.checks) != 4 {
		t.Fatalf("checks = %d, want 4", len(r.checks))
	}
}
