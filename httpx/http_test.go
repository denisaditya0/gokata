package httpx

import (
	"bytes"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/httpx/request"
	"github.com/denisaditya0/gokata/httpx/response"
	"github.com/denisaditya0/gokata/state"
)

func TestConsoleLogsRouteToStateWriter(t *testing.T) {
	previous := state.Console()
	var buf bytes.Buffer
	state.SetConsole(&buf)
	defer state.SetConsole(previous)

	req, err := request.New("GET", "https://example.test/items?token=supersecretvalue").Build()
	if err != nil {
		t.Fatal(err)
	}
	resp := (&Client{Log: true}).do(req, true)
	if resp == nil || resp.Error != nil {
		t.Fatalf("dry run response = %+v", resp)
	}
	out := buf.String()
	if !strings.Contains(out, "dry-run") || !strings.Contains(out, "example.test") {
		t.Errorf("console output missing dry-run line: %q", out)
	}
	if strings.Contains(out, "supersecretvalue") {
		t.Errorf("console output leaked a credential: %q", out)
	}
}

func TestRedactJSONFallbackMasksText(t *testing.T) {
	cases := []string{
		"password=hunter22",
		"Authorization: Bearer abcdefghijklmnopqrst",
		"https://user:hunter22@example.com/x",
	}
	for _, raw := range cases {
		out := string(redactJSON(events.NewRedactor(), nil, []byte(raw)))
		if strings.Contains(out, "hunter22") || strings.Contains(out, "abcdefghijklmnopqrst") {
			t.Errorf("%q was not redacted: %q", raw, out)
		}
	}
}

func TestClientDryRunHonorsLogFlag(t *testing.T) {
	previous := state.Console()
	var buf bytes.Buffer
	state.SetConsole(&buf)
	defer state.SetConsole(previous)

	req, err := request.New("GET", "/items?token=supersecretvalue").Build()
	if err != nil {
		t.Fatal(err)
	}
	resp := (&Client{Log: false}).do(req, true)
	if resp.Error != nil {
		t.Fatalf("dry run response = %+v", resp)
	}
	if buf.Len() != 0 {
		t.Errorf("Log=false printed console output: %q", buf.String())
	}
}

func TestResolveURL(t *testing.T) {
	cases := []struct {
		base, target, want string
	}{
		{"http://localhost:8080", "/auth/login", "http://localhost:8080/auth/login"},
		{"http://localhost:8080/api", "/auth/login?x=1", "http://localhost:8080/api/auth/login?x=1"},
		{"http://localhost:8080", "http://other/x", "http://other/x"},
		{"http://localhost:8080", "users", "http://localhost:8080/users"},
		{"http://localhost:8080/", "/users", "http://localhost:8080/users"},
		{"http://localhost:8080/api/", "users?x=1", "http://localhost:8080/api/users?x=1"},
		{"http://localhost:8080/api", "?x=1", "http://localhost:8080/api?x=1"},
	}
	for _, tc := range cases {
		got, err := resolveURL(tc.base, tc.target)
		if err != nil {
			t.Fatalf("resolveURL(%q, %q): %v", tc.base, tc.target, err)
		}
		if got != tc.want {
			t.Errorf("resolveURL(%q, %q) = %q, want %q", tc.base, tc.target, got, tc.want)
		}
	}
	if _, err := resolveURL("http://localhost", "http://[::1"); err == nil {
		t.Error("bad url should error")
	}
}

func TestReadBodyCapsAtLimit(t *testing.T) {
	data, truncated, err := readBody(strings.NewReader("hello world"), 5)
	if err != nil || string(data) != "hello" || !truncated {
		t.Errorf("capped read = %q, truncated=%v, err=%v", data, truncated, err)
	}
	data, truncated, err = readBody(strings.NewReader("hello"), 5)
	if err != nil || string(data) != "hello" || truncated {
		t.Errorf("exact read = %q, truncated=%v, err=%v", data, truncated, err)
	}
	data, truncated, err = readBody(strings.NewReader("hi"), 5)
	if err != nil || string(data) != "hi" || truncated {
		t.Errorf("short read = %q, truncated=%v, err=%v", data, truncated, err)
	}
	if _, _, err := readBody(errReader{}, 5); err == nil {
		t.Error("reader error should propagate")
	}
	data, truncated, err = readBody(strings.NewReader("hello"), math.MaxInt64)
	if err != nil || string(data) != "hello" || truncated {
		t.Errorf("MaxInt64 cap = %q, truncated=%v, err=%v", data, truncated, err)
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("boom") }

func TestExecuteHTTPRequestReturnsResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Trace", "trace-1")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"title":"Item","total":2}`))
	}))
	defer srv.Close()

	client := quietClient()
	ResetScenarioLogs()

	req, err := request.New("GET", srv.URL+"/items").Build()
	if err != nil {
		t.Fatal(err)
	}
	resp := client.do(req, false)
	if resp.Error != nil {
		t.Fatalf("Error = %v", resp.Error)
	}
	if resp.StatusCode != http.StatusCreated || resp.Header.Get("X-Trace") != "trace-1" {
		t.Errorf("status=%d header=%q", resp.StatusCode, resp.Header.Get("X-Trace"))
	}
	if string(resp.RawBody) != `{"title":"Item","total":2}` {
		t.Errorf("RawBody = %q", resp.RawBody)
	}
	if title, err := resp.QueryString("title"); err != nil || title != "Item" {
		t.Errorf("QueryString = %q, %v", title, err)
	}
	if resp.Truncated || resp.Duration <= 0 {
		t.Errorf("truncated=%v duration=%v", resp.Truncated, resp.Duration)
	}
	if logs := GetScenarioLogs(); len(logs) != 1 || logs[0].Status != http.StatusCreated {
		t.Errorf("scenario logs = %+v", logs)
	}
}

func TestExecuteHTTPRequestCapsLargeBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("a", response.MaxBodyBytes+16)))
	}))
	defer srv.Close()

	client := quietClient()
	ResetScenarioLogs()

	req, err := http.NewRequest("GET", srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp := client.do(req, false)
	if resp.Error != nil {
		t.Fatalf("Error = %v", resp.Error)
	}
	if !resp.Truncated || len(resp.RawBody) != response.MaxBodyBytes {
		t.Errorf("truncated=%v len=%d", resp.Truncated, len(resp.RawBody))
	}
}

func TestExecuteHTTPRequestNoURL(t *testing.T) {
	resp := ExecuteHTTPRequest(nil)
	if resp == nil || resp.Error == nil {
		t.Fatalf("expected error response, got %+v", resp)
	}
}
