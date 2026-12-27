package response

import (
	"testing"
	"time"
)

func sample() *Response {
	return New(
		[]string{"id", "user_name", "active", "score", "note"},
		[]map[string]any{
			{"id": int64(7), "user_name": []byte("alice"), "active": true, "score": 9.5, "note": nil},
			{"id": int64(8), "user_name": []byte("bob"), "active": false, "score": 2.5, "note": []byte("ok")},
		},
		0, 0, 3*time.Millisecond,
	)
}

func TestAccessors(t *testing.T) {
	r := sample()
	if r.Count() != 2 {
		t.Errorf("count = %d, want 2", r.Count())
	}
	row, err := r.Row(1)
	if err != nil || row["user_name"] == nil {
		t.Fatalf("row 1 = %v, %v", row, err)
	}
	if _, err := r.Row(2); err == nil {
		t.Fatal("expected out of range error")
	}
	if got, err := r.String("user_name"); err != nil || got != "alice" {
		t.Errorf("String = %q, %v", got, err)
	}
	if got, err := r.Int("id"); err != nil || got != 7 {
		t.Errorf("Int = %d, %v", got, err)
	}
	if got, err := r.Bool("active"); err != nil || !got {
		t.Errorf("Bool = %v, %v", got, err)
	}
	if _, err := r.Value("missing"); err == nil {
		t.Fatal("expected missing column error")
	}
	if _, err := r.String("note"); err == nil {
		t.Fatal("expected null error")
	}
	if _, err := r.Int("user_name"); err == nil {
		t.Fatal("expected conversion error")
	}
}

func TestDecode(t *testing.T) {
	type user struct {
		ID     int64   `db:"id"`
		Name   string  `db:"user_name"`
		Active bool
		Note   *string
	}
	var got user
	if err := sample().Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.ID != 7 || got.Name != "alice" || !got.Active || got.Note != nil {
		t.Fatalf("decoded = %+v", got)
	}

	var m map[string]any
	if err := sample().Decode(&m); err != nil {
		t.Fatalf("decode map: %v", err)
	}
	if m["id"] != int64(7) || m["user_name"] == nil {
		t.Fatalf("decoded map = %v", m)
	}
}

func TestDecodeAll(t *testing.T) {
	type user struct {
		ID   int64  `db:"id"`
		Name string `db:"user_name"`
	}
	var got []user
	if err := sample().DecodeAll(&got); err != nil {
		t.Fatalf("decode all: %v", err)
	}
	if len(got) != 2 || got[0].Name != "alice" || got[1].ID != 8 {
		t.Fatalf("decoded = %+v", got)
	}
}

func TestDecodeErrors(t *testing.T) {
	var v int
	if err := sample().Decode(&v); err == nil {
		t.Fatal("expected pointer-to-int error")
	}
	if err := sample().Decode(v); err == nil {
		t.Fatal("expected non-pointer error")
	}
	var rows []int
	if err := sample().DecodeAll(&rows); err == nil {
		t.Fatal("expected slice-of-int error")
	}
	empty := New([]string{"id"}, nil, 0, 0, 0)
	var s struct{ ID int64 }
	if err := empty.Decode(&s); err == nil {
		t.Fatal("expected no rows error")
	}
	var badMap map[int]any
	if err := sample().Decode(&badMap); err == nil {
		t.Fatal("expected map key error")
	}
}

func TestExecResponse(t *testing.T) {
	r := New(nil, nil, 3, 11, time.Millisecond)
	if r.Count() != 3 || r.RowsAffected != 3 || r.LastInsertId != 11 {
		t.Fatalf("exec response = %+v", r)
	}
}
