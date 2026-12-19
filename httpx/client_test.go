package httpx

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/denisaditya0/gokata/config"
)

func quietClient() *Client {
	c := NewClient(&config.Config{})
	c.Log = false
	return c
}

func TestNewClientFromConfig(t *testing.T) {
	c := NewClient(&config.Config{BaseURL: "https://api.example.com", Timeout: "5s", Retry: 2})
	if c.BaseURL != "https://api.example.com" || c.Timeout != 5*time.Second || c.Retry.Max != 2 {
		t.Errorf("config not mapped: %+v", c)
	}
	if c.Retry.Base != defaultRetryBase || c.Retry.MaxDelay != defaultRetryMax || c.Retry.Jitter != defaultRetryJitter {
		t.Errorf("retry defaults missing: %+v", c.Retry)
	}
	if c.Transport == nil || !c.Log {
		t.Errorf("transport/log defaults missing: %+v", c)
	}

	c = NewClient(nil)
	if c.BaseURL != defaultBaseURL || c.Timeout != defaultTimeout {
		t.Errorf("nil config defaults = %q %v", c.BaseURL, c.Timeout)
	}
	for _, raw := range []string{"", "bad", "-1s", "0s"} {
		if got := parseTimeout(raw); got != defaultTimeout {
			t.Errorf("parseTimeout(%q) = %v, want %v", raw, got, defaultTimeout)
		}
	}
}

func TestRetryPolicyShouldRetry(t *testing.T) {
	p := RetryPolicy{Max: 2}
	cases := []struct {
		method string
		status int
		want   bool
	}{
		{"GET", 500, true},
		{"get", 429, true},
		{"PUT", 503, true},
		{"DELETE", 502, true},
		{"GET", 404, false},
		{"GET", 200, false},
		{"POST", 500, false},
		{"POST", 429, false},
		{"PATCH", 500, false},
	}
	for _, tc := range cases {
		if got := p.shouldRetryStatus(tc.method, tc.status); got != tc.want {
			t.Errorf("shouldRetryStatus(%s, %d) = %v, want %v", tc.method, tc.status, got, tc.want)
		}
	}
	if (RetryPolicy{}).shouldRetryStatus("GET", 500) {
		t.Error("Max 0 must not retry")
	}
	if !p.shouldRetryError("GET") || p.shouldRetryError("POST") || (RetryPolicy{}).shouldRetryError("GET") {
		t.Error("transport-error retry is idempotent-only and requires Max > 0")
	}
}

func TestRetryPolicyDelay(t *testing.T) {
	p := RetryPolicy{Base: 100 * time.Millisecond, MaxDelay: 300 * time.Millisecond}
	for attempt, want := range []time.Duration{100 * time.Millisecond, 200 * time.Millisecond, 300 * time.Millisecond, 300 * time.Millisecond} {
		if got := p.delay(attempt, 0, false); got != want {
			t.Errorf("delay(%d) = %v, want %v", attempt, got, want)
		}
	}
	if got := p.delay(0, 2*time.Second, true); got != 2*time.Second {
		t.Errorf("Retry-After should win, got %v", got)
	}
	if got := p.delay(0, 0, true); got != 0 {
		t.Errorf("Retry-After: 0 should retry immediately, got %v", got)
	}

	defaults := RetryPolicy{}
	if got := defaults.delay(0, 0, false); got != defaultRetryBase {
		t.Errorf("default base delay = %v", got)
	}
	if got := defaults.delay(10, 0, false); got != defaultRetryMax {
		t.Errorf("default max delay = %v", got)
	}

	jittered := RetryPolicy{Base: 100 * time.Millisecond, MaxDelay: time.Second, Jitter: 0.5}
	for i := 0; i < 100; i++ {
		got := jittered.delay(0, 0, false)
		if got < 50*time.Millisecond || got > 150*time.Millisecond {
			t.Fatalf("jittered delay %v outside [50ms,150ms]", got)
		}
	}
}

func TestRetryAfterDuration(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		header http.Header
		want   time.Duration
		ok     bool
	}{
		{"seconds", http.Header{"Retry-After": {"2"}}, 2 * time.Second, true},
		{"zero", http.Header{"Retry-After": {"0"}}, 0, true},
		{"negative", http.Header{"Retry-After": {"-5"}}, 0, false},
		{"date", http.Header{"Retry-After": {now.Add(3 * time.Second).Format(http.TimeFormat)}}, 3 * time.Second, true},
		{"past date", http.Header{"Retry-After": {now.Add(-3 * time.Second).Format(http.TimeFormat)}}, 0, true},
		{"garbage", http.Header{"Retry-After": {"soon"}}, 0, false},
		{"empty", http.Header{"Retry-After": {""}}, 0, false},
		{"nil header", nil, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := retryAfterDuration(tc.header, now)
			if got != tc.want || ok != tc.ok {
				t.Errorf("retryAfterDuration = %v, %v; want %v, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestClientRetriesServerErrors(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := quietClient()
	c.Retry = RetryPolicy{Max: 2, Base: time.Millisecond, MaxDelay: 5 * time.Millisecond}
	req, err := http.NewRequest("GET", srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp := c.do(req, false)
	if resp.Error != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("resp = %d, %v", resp.StatusCode, resp.Error)
	}
	if hits.Load() != 2 {
		t.Errorf("hits = %d, want 2", hits.Load())
	}
}

func TestClientDoesNotRetryPost(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := quietClient()
	c.Retry = RetryPolicy{Max: 2, Base: time.Millisecond, MaxDelay: 5 * time.Millisecond}
	req, err := http.NewRequest("POST", srv.URL, strings.NewReader(`{"a":1}`))
	if err != nil {
		t.Fatal(err)
	}
	resp := c.do(req, false)
	if resp.Error != nil || resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("resp = %d, %v", resp.StatusCode, resp.Error)
	}
	if hits.Load() != 1 {
		t.Errorf("hits = %d, want 1 (POST is not idempotent)", hits.Load())
	}
}

func TestClientRetries429WithRetryAfter(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := quietClient()
	c.Retry = RetryPolicy{Max: 1, Base: 2 * time.Millisecond, MaxDelay: 5 * time.Millisecond}
	req, err := http.NewRequest("GET", srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp := c.do(req, false)
	if resp.Error != nil || resp.StatusCode != http.StatusOK || hits.Load() != 2 {
		t.Fatalf("status=%d err=%v hits=%d", resp.StatusCode, resp.Error, hits.Load())
	}
}

type countingTransport struct {
	hits int
	err  error
}

func (t *countingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	t.hits++
	return nil, t.err
}

func TestClientRetriesTransportErrorsIdempotentOnly(t *testing.T) {
	tr := &countingTransport{err: errors.New("connection reset")}
	c := quietClient()
	c.Transport = tr
	c.Retry = RetryPolicy{Max: 2, Base: time.Millisecond, MaxDelay: 5 * time.Millisecond}

	getReq, _ := http.NewRequest("GET", "http://example.invalid/x", nil)
	if resp := c.do(getReq, false); resp.Error == nil {
		t.Fatal("expected transport error")
	}
	if tr.hits != 3 {
		t.Errorf("GET attempts = %d, want 3", tr.hits)
	}

	tr.hits = 0
	postReq, _ := http.NewRequest("POST", "http://example.invalid/x", strings.NewReader("x"))
	if resp := c.do(postReq, false); resp.Error == nil {
		t.Fatal("expected transport error")
	}
	if tr.hits != 1 {
		t.Errorf("POST attempts = %d, want 1", tr.hits)
	}
}

func TestClientSigner(t *testing.T) {
	var gotSign string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSign = r.Header.Get("X-Sign")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := quietClient()
	c.Sign = func(req *http.Request) error {
		req.Header.Set("X-Sign", "sig")
		return nil
	}
	req, _ := http.NewRequest("GET", srv.URL, nil)
	resp := c.do(req, false)
	if resp.Error != nil || resp.StatusCode != http.StatusOK || gotSign != "sig" {
		t.Fatalf("status=%d err=%v sign=%q", resp.StatusCode, resp.Error, gotSign)
	}

	noKey := errors.New("no key")
	var hits atomic.Int32
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer srv2.Close()
	c.Sign = func(*http.Request) error { return noKey }
	req, _ = http.NewRequest("GET", srv2.URL, nil)
	resp = c.do(req, false)
	if resp.Error == nil || !errors.Is(resp.Error, noKey) || hits.Load() != 0 {
		t.Fatalf("signer error = %v, hits = %d", resp.Error, hits.Load())
	}
}

func TestClientPerRequestTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer srv.Close()

	c := quietClient()
	c.Timeout = 20 * time.Millisecond
	req, _ := http.NewRequest("GET", srv.URL, nil)
	resp := c.do(req, false)
	if resp.Error == nil || !errors.Is(resp.Error, context.DeadlineExceeded) {
		t.Fatalf("client timeout error = %v", resp.Error)
	}

	c.Timeout = 5 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	req, _ = http.NewRequestWithContext(ctx, "GET", srv.URL, nil)
	resp = c.do(req, false)
	if resp.Error == nil || !errors.Is(resp.Error, context.DeadlineExceeded) {
		t.Fatalf("context deadline error = %v", resp.Error)
	}
}

func TestClientCookieJar(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/set" {
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "abc", Path: "/"})
			return
		}
		_, _ = w.Write([]byte(r.Header.Get("Cookie")))
	}))
	defer srv.Close()

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := quietClient()
	c.Jar = jar
	setReq, _ := http.NewRequest("GET", srv.URL+"/set", nil)
	if resp := c.do(setReq, false); resp.Error != nil {
		t.Fatalf("set cookie: %v", resp.Error)
	}
	checkReq, _ := http.NewRequest("GET", srv.URL+"/check", nil)
	resp := c.do(checkReq, false)
	if resp.Error != nil || string(resp.RawBody) != "sid=abc" {
		t.Errorf("cookie echo = %q, %v", resp.RawBody, resp.Error)
	}
}

func TestClientTLSAndProxy(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := quietClient()
	// The httptest TLS server uses a self-signed certificate.
	c.Transport = NewTransport(&tls.Config{InsecureSkipVerify: true}, nil)
	req, _ := http.NewRequest("GET", srv.URL, nil)
	resp := c.do(req, false)
	if resp.Error != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("TLS request = %d, %v", resp.StatusCode, resp.Error)
	}

	proxyURL, _ := url.Parse("http://proxy.example:8080")
	transport := NewTransport(nil, http.ProxyURL(proxyURL))
	target, _ := http.NewRequest("GET", "http://target.example", nil)
	got, err := transport.Proxy(target)
	if err != nil || got == nil || got.String() != proxyURL.String() {
		t.Errorf("proxy = %v, %v", got, err)
	}
	if NewTransport(nil, nil).Proxy == nil {
		t.Error("nil proxy should keep environment proxy settings")
	}
}

func TestClientRelativeURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.URL.Path))
	}))
	defer srv.Close()

	c := quietClient()
	c.BaseURL = srv.URL
	req, _ := http.NewRequest("GET", "/items?x=1", nil)
	resp := c.do(req, false)
	if resp.Error != nil || string(resp.RawBody) != "/items" {
		t.Fatalf("relative URL = %q, %v", resp.RawBody, resp.Error)
	}

	bare := &Client{Log: false}
	req, _ = http.NewRequest("GET", "/items", nil)
	if resp := bare.do(req, false); resp.Error == nil || !strings.Contains(resp.Error.Error(), "base URL") {
		t.Errorf("missing base URL error = %v", resp.Error)
	}
}

func TestClientDryRunStubsRequest(t *testing.T) {
	var hits, signs atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer srv.Close()

	c := quietClient()
	c.Sign = func(*http.Request) error {
		signs.Add(1)
		return nil
	}
	req, _ := http.NewRequest("GET", srv.URL+"/x", nil)
	resp := c.do(req, true)
	if resp.Error != nil || resp.StatusCode != 0 {
		t.Fatalf("dry-run resp = %d, %v", resp.StatusCode, resp.Error)
	}
	if _, ok := resp.Body.(map[string]any); !ok {
		t.Errorf("dry-run Body = %#v", resp.Body)
	}
	if hits.Load() != 0 || signs.Load() != 0 {
		t.Errorf("dry-run hits=%d signs=%d, want 0", hits.Load(), signs.Load())
	}
}

func TestClientRetryRespectsContext(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := quietClient()
	c.Retry = RetryPolicy{Max: 3, Base: time.Hour, MaxDelay: time.Hour}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL, nil)
	resp := c.do(req, false)
	if resp.Error == nil || !errors.Is(resp.Error, context.DeadlineExceeded) {
		t.Fatalf("retry context error = %v", resp.Error)
	}
	if hits.Load() != 1 {
		t.Errorf("hits = %d, want 1 before backoff canceled", hits.Load())
	}
}

type failingBody struct {
	err    error
	closed bool
}

func (b *failingBody) Read([]byte) (int, error) { return 0, b.err }
func (b *failingBody) Close() error {
	b.closed = true
	return nil
}

func TestClientReturnsRequestBodyReadError(t *testing.T) {
	c := quietClient()
	body := &failingBody{err: errors.New("boom")}
	req, err := http.NewRequest("POST", "http://example.invalid/x", body)
	if err != nil {
		t.Fatal(err)
	}
	resp := c.do(req, false)
	if resp.Error == nil || !strings.Contains(resp.Error.Error(), "read request body") {
		t.Fatalf("resp.Error = %v", resp.Error)
	}
	if !body.closed {
		t.Error("request body was not closed after the read failed")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestNewTransportFallsBackForCustomDefault(t *testing.T) {
	original := http.DefaultTransport
	defer func() { http.DefaultTransport = original }()
	http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("unused")
	})
	transport := NewTransport(nil, nil)
	if transport == nil || transport.Proxy == nil || transport.MaxIdleConnsPerHost != 10 {
		t.Errorf("fallback transport = %+v", transport)
	}
}

func TestDefaultClientSingleton(t *testing.T) {
	if DefaultClient() != DefaultClient() {
		t.Error("DefaultClient should return the same client")
	}
	CloseHTTPConnections()
}
