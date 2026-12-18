package response

import (
	"net/http"
	"reflect"
	"testing"
	"time"
)

func TestNewDecodesJSONBody(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want any
	}{
		{"object", `{"ok":true,"total":2}`, map[string]any{"ok": true, "total": float64(2)}},
		{"array", `[1,2]`, []any{float64(1), float64(2)}},
		{"scalar", `"hello"`, "hello"},
		{"non-json", `<html>nope</html>`, nil},
		{"empty", ``, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := New(200, http.Header{"X-Trace": {"1"}}, []byte(tc.raw), 5*time.Millisecond, false)
			if r.StatusCode != 200 || r.Header.Get("X-Trace") != "1" ||
				r.Duration != 5*time.Millisecond || string(r.RawBody) != tc.raw {
				t.Fatalf("metadata lost: %+v", r)
			}
			if !reflect.DeepEqual(r.Body, tc.want) {
				t.Errorf("Body = %#v, want %#v", r.Body, tc.want)
			}
		})
	}
}

func TestDecode(t *testing.T) {
	type login struct {
		Token string `json:"accessToken"`
	}
	r := New(200, nil, []byte(`{"accessToken":"abc"}`), 0, false)
	var got login
	if err := r.Decode(&got); err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if got.Token != "abc" {
		t.Errorf("Token = %q", got.Token)
	}

	var bad login
	if err := New(200, nil, nil, 0, false).Decode(&bad); err == nil {
		t.Error("empty body should error")
	}
	if err := New(200, nil, []byte("not json"), 0, false).Decode(&bad); err == nil {
		t.Error("invalid JSON should error")
	}
}

func TestQueryHelpers(t *testing.T) {
	r := New(200, nil, []byte(`{"title":"Item","total":3,"nested":{"n":4},"ratio":1.5}`), 0, false)

	got, err := r.Query("nested.n")
	if err != nil || got != float64(4) {
		t.Errorf("Query = %v, %v", got, err)
	}
	if _, err := r.Query("nested["); err == nil {
		t.Error("bad expression should error")
	}

	cases := []struct {
		expr string
		want string
		ok   bool
	}{
		{"title", "Item", true},
		{"total", "3", true},
		{"missing", "", false},
	}
	for _, tc := range cases {
		got, err := r.QueryString(tc.expr)
		if (err == nil) != tc.ok || got != tc.want {
			t.Errorf("QueryString(%q) = %q, %v; want %q, ok=%v", tc.expr, got, err, tc.want, tc.ok)
		}
	}

	if n, err := r.QueryInt("total"); err != nil || n != 3 {
		t.Errorf("QueryInt(total) = %d, %v", n, err)
	}
	if n, err := r.QueryInt("ratio"); err != nil || n != 1 {
		t.Errorf("QueryInt(ratio) = %d, %v", n, err)
	}
	if _, err := r.QueryInt("title"); err == nil {
		t.Error("QueryInt on string should error")
	}
	if _, err := r.QueryInt("missing"); err == nil {
		t.Error("QueryInt on nil should error")
	}

	intResp := &Response{Body: map[string]any{"n": 7}}
	if n, err := intResp.QueryInt("n"); err != nil || n != 7 {
		t.Errorf("QueryInt(int) = %d, %v", n, err)
	}
}

func TestTruncatedIsPreserved(t *testing.T) {
	r := New(200, nil, []byte(`{"a":1}`), 0, true)
	if !r.Truncated {
		t.Error("Truncated flag lost")
	}
}
