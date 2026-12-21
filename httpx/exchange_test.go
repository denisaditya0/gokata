package httpx

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/httpx/request"
	"github.com/denisaditya0/gokata/state"
)

func bodyTypeServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/object":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"ok":true,"total":2}`)
		case "/array":
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_, _ = io.WriteString(w, `[1,"two"]`)
		case "/string":
			_, _ = io.WriteString(w, `"hello"`)
		case "/number":
			_, _ = io.WriteString(w, `42`)
		case "/bool":
			_, _ = io.WriteString(w, `true`)
		case "/null":
			_, _ = io.WriteString(w, `null`)
		case "/invalid":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"oops":`)
		case "/empty":
			w.WriteHeader(http.StatusNoContent)
		case "/binary":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write([]byte{0x89, 'P', 'N', 'G', 0x00, 0xff})
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestExchangeResponseBodyTypes(t *testing.T) {
	srv := bodyTypeServer(t)
	defer srv.Close()
	c := quietClient()

	cases := []struct {
		path    string
		want    any
		nilBody bool
	}{
		{path: "/object", want: map[string]any{"ok": true, "total": float64(2)}},
		{path: "/array", want: []any{float64(1), "two"}},
		{path: "/string", want: "hello"},
		{path: "/number", want: float64(42)},
		{path: "/bool", want: true},
		{path: "/null", nilBody: true},
		{path: "/invalid", nilBody: true},
		{path: "/empty", nilBody: true},
		{path: "/binary", nilBody: true},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, srv.URL+tc.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			resp := c.do(req, false)
			if resp.Error != nil {
				t.Fatalf("error = %v", resp.Error)
			}
			if tc.nilBody {
				if resp.Body != nil {
					t.Fatalf("Body = %#v, want nil", resp.Body)
				}
				return
			}
			if !reflect.DeepEqual(resp.Body, tc.want) {
				t.Fatalf("Body = %#v, want %#v", resp.Body, tc.want)
			}
		})
	}
}

func TestExchangeDecodeAndEmptyBody(t *testing.T) {
	srv := bodyTypeServer(t)
	defer srv.Close()
	c := quietClient()

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/object", nil)
	resp := c.do(req, false)
	var decoded struct {
		OK    bool `json:"ok"`
		Total int  `json:"total"`
	}
	if err := resp.Decode(&decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !decoded.OK || decoded.Total != 2 {
		t.Errorf("decoded = %+v", decoded)
	}

	empty, _ := http.NewRequest(http.MethodGet, srv.URL+"/empty", nil)
	resp = c.do(empty, false)
	if resp.StatusCode != http.StatusNoContent || len(resp.RawBody) != 0 {
		t.Errorf("204 = %d %q", resp.StatusCode, resp.RawBody)
	}
	if err := resp.Decode(&decoded); err == nil {
		t.Error("Decode on an empty body must error")
	}
}

func TestExchangeCookies(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "s1", Path: "/api"})
			http.SetCookie(w, &http.Cookie{Name: "scoped", Value: "x", Path: "/other"})
			w.WriteHeader(http.StatusNoContent)
		case "/logout":
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "", Path: "/api", MaxAge: -1})
			w.WriteHeader(http.StatusNoContent)
		default:
			_, _ = io.WriteString(w, r.Header.Get("Cookie"))
		}
	}))
	defer srv.Close()

	get := func(c *Client, path string, extra ...*http.Request) string {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(extra) > 0 {
			req = extra[0]
		}
		resp := c.do(req, false)
		if resp.Error != nil {
			t.Fatalf("%s: %v", path, resp.Error)
		}
		return string(resp.RawBody)
	}

	// No jar: Set-Cookie is never replayed.
	plain := quietClient()
	get(plain, "/login")
	if got := get(plain, "/api/me"); got != "" {
		t.Errorf("without a jar the cookie came back: %q", got)
	}

	// cookies: true installs a jar; path scoping is honored.
	withJar := NewClient(&config.Config{Cookies: true})
	withJar.Log = false
	get(withJar, "/login")
	if got := get(withJar, "/api/me"); got != "sid=s1" {
		t.Errorf("/api/me cookie = %q", got)
	}
	if got := get(withJar, "/other/me"); got != "scoped=x" {
		t.Errorf("/other/me cookie = %q", got)
	}
	if got := get(withJar, "/me"); got != "" {
		t.Errorf("/me must not receive path-scoped cookies: %q", got)
	}

	// A request-level cookie merges with the jar.
	req, err := request.New(http.MethodGet, srv.URL+"/api/me").Cookie("extra", "1").Build()
	if err != nil {
		t.Fatal(err)
	}
	got := get(withJar, "", req)
	if !strings.Contains(got, "sid=s1") || !strings.Contains(got, "extra=1") {
		t.Errorf("merged cookie = %q", got)
	}

	// Max-Age=-1 clears the cookie.
	get(withJar, "/logout")
	if got := get(withJar, "/api/me"); strings.Contains(got, "sid=s1") {
		t.Errorf("cleared cookie was replayed: %q", got)
	}
}

func TestExchangeFormMultipartRaw(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/form":
			if err := r.ParseForm(); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			fmt.Fprintf(w, "%s|%s|%s", r.PostForm.Get("a"), r.PostForm.Get("b"), r.Header.Get("Content-Type"))
		case "/multipart":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			file, header, err := r.FormFile("upload")
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			defer file.Close()
			data, _ := io.ReadAll(file)
			fmt.Fprintf(w, "%s|%s|%s", r.FormValue("title"), header.Filename, data)
		case "/raw":
			data, _ := io.ReadAll(r.Body)
			fmt.Fprintf(w, "%s|%s", r.Header.Get("Content-Type"), data)
		}
	}))
	defer srv.Close()
	c := quietClient()

	formReq, err := request.New(http.MethodPost, srv.URL+"/form").
		Form(url.Values{"a": {"x y"}, "b": {"1"}}).Build()
	if err != nil {
		t.Fatal(err)
	}
	if body := string(c.do(formReq, false).RawBody); body != "x y|1|application/x-www-form-urlencoded" {
		t.Errorf("form body = %q", body)
	}

	multipartReq, err := request.New(http.MethodPost, srv.URL+"/multipart").
		Multipart(map[string]string{"title": "doc"}, request.File{
			Field: "upload", Name: "a.txt", ContentType: "text/plain", Data: []byte("hello"),
		}).Build()
	if err != nil {
		t.Fatal(err)
	}
	if body := string(c.do(multipartReq, false).RawBody); body != "doc|a.txt|hello" {
		t.Errorf("multipart body = %q", body)
	}

	rawReq, err := request.New(http.MethodPost, srv.URL+"/raw").
		Raw("text/plain", []byte("bytes")).Build()
	if err != nil {
		t.Fatal(err)
	}
	if body := string(c.do(rawReq, false).RawBody); body != "text/plain|bytes" {
		t.Errorf("raw body = %q", body)
	}
}

func TestExchangeGzipIsDecoded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Encoding", "gzip")
		gz := gzip.NewWriter(w)
		_, _ = gz.Write([]byte(`{"ok":true}`))
		_ = gz.Close()
	}))
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/", nil)
	resp := quietClient().do(req, false)
	if resp.Error != nil {
		t.Fatal(resp.Error)
	}
	if string(resp.RawBody) != `{"ok":true}` {
		t.Errorf("transport did not decompress: %q", resp.RawBody)
	}
	if body, ok := resp.Body.(map[string]any); !ok || body["ok"] != true {
		t.Errorf("Body = %#v", resp.Body)
	}
}

func TestExchangeTruncatedBodyKeepsClientUsable(t *testing.T) {
	big := strings.Repeat("a", 1000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/big" {
			_, _ = io.WriteString(w, big)
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()

	c := quietClient()
	c.MaxBodyBytes = 10

	bigReq, _ := http.NewRequest(http.MethodGet, srv.URL+"/big", nil)
	resp := c.do(bigReq, false)
	if resp.Error != nil || !resp.Truncated || string(resp.RawBody) != big[:10] {
		t.Fatalf("truncated = %v, %q, %v", resp.Truncated, resp.RawBody, resp.Error)
	}

	okReq, _ := http.NewRequest(http.MethodGet, srv.URL+"/ok", nil)
	resp = c.do(okReq, false)
	if resp.Error != nil || string(resp.RawBody) != "ok" {
		t.Fatalf("client unusable after truncation: %q, %v", resp.RawBody, resp.Error)
	}
}

func TestExchangeRetriesReplayBody(t *testing.T) {
	var hits atomic.Int32
	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(data))
		mu.Unlock()
		if hits.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := quietClient()
	c.Retry.Max = 1
	c.Retry.Base = time.Millisecond
	c.Retry.Jitter = 0

	req, err := request.New(http.MethodPut, srv.URL+"/item").Raw("text/plain", []byte("payload")).Build()
	if err != nil {
		t.Fatal(err)
	}
	resp := c.do(req, false)
	if resp.Error != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("response = %d, %v", resp.StatusCode, resp.Error)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 || bodies[0] != "payload" || bodies[1] != "payload" {
		t.Errorf("retried bodies = %q", bodies)
	}
}

func TestExchangeLogRedactsRequestAndURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer srv.Close()

	var console bytes.Buffer
	previous := state.Console()
	state.SetConsole(&console)
	defer state.SetConsole(previous)
	ResetScenarioLogs()
	defer ResetScenarioLogs()
	state.SetCurrentStepRef(state.StepRef{Name: "login", Service: "auth", Endpoint: "login", Condition: "success"})
	defer state.SetCurrentStepRef(state.StepRef{})

	c := NewClient(&config.Config{BaseURL: srv.URL})
	c.Log = true
	req, err := request.New(http.MethodPost, "/login?token=hunter22").
		JSON(map[string]any{"user": "emily", "password": "hunter22"}).Build()
	if err != nil {
		t.Fatal(err)
	}
	if resp := c.do(req, false); resp.Error != nil {
		t.Fatal(resp.Error)
	}

	if strings.Contains(console.String(), "hunter22") {
		t.Errorf("console leaked a secret:\n%s", console.String())
	}
	logs := GetScenarioLogs()
	if len(logs) != 1 {
		t.Fatalf("step logs = %d", len(logs))
	}
	if strings.Contains(logs[0].URL, "hunter22") {
		t.Errorf("step log URL = %q", logs[0].URL)
	}
	if text := fmt.Sprint(logs[0].Request); strings.Contains(text, "hunter22") || !strings.Contains(text, "***") {
		t.Errorf("step log request = %q", text)
	}
}
