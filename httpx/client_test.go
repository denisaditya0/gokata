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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/httpx/response"
	"github.com/denisaditya0/gokata/state"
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
	if c.Transport == nil || !c.Log || c.MaxBodyBytes != response.MaxBodyBytes {
		t.Errorf("transport/log/body defaults missing: %+v", c)
	}
	if c.Jar != nil || c.ServiceBaseURLs != nil {
		t.Errorf("optional client fields should stay unset: %+v", c)
	}

	c = NewClient(nil)
	if c.BaseURL != "" || c.Timeout != defaultTimeout {
		t.Errorf("nil config defaults = %q %v", c.BaseURL, c.Timeout)
	}
	if c.MaxBodyBytes != response.MaxBodyBytes || !c.Log || c.Jar != nil {
		t.Errorf("nil config client = %+v", c)
	}
	for _, raw := range []string{"", "bad", "-1s", "0s"} {
		if got := parseTimeout(raw); got != defaultTimeout {
			t.Errorf("parseTimeout(%q) = %v, want %v", raw, got, defaultTimeout)
		}
	}
}

func TestNewClientMapsAllOptions(t *testing.T) {
	jitter := 0.35
	logOff := false
	cfg := &config.Config{
		BaseURL: "https://api.example.com",
		ServiceBaseURLs: map[string]string{
			"auth":     "https://auth.example.com",
			"products": "https://products.example.com/api",
		},
		Timeout:       "3s",
		Retry:         4,
		RetryBase:     "50ms",
		RetryMaxDelay: "1s",
		RetryJitter:   &jitter,
		HTTPLog:       &logOff,
		MaxBodyBytes:  2048,
		Cookies:       true,
		Proxy:         "http://proxy.example:8080",
		TLS:           config.TLSConfig{InsecureSkipVerify: true},
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	c := NewClient(cfg)
	if c.BaseURL != cfg.BaseURL || c.Timeout != 3*time.Second {
		t.Errorf("base/timeout = %q %v", c.BaseURL, c.Timeout)
	}
	if c.Retry.Max != 4 || c.Retry.Base != 50*time.Millisecond ||
		c.Retry.MaxDelay != time.Second || c.Retry.Jitter != 0.35 {
		t.Errorf("retry = %+v", c.Retry)
	}
	if c.MaxBodyBytes != 2048 || c.Log || c.Jar == nil {
		t.Errorf("client options = %+v", c)
	}
	cfg.ServiceBaseURLs["auth"] = "https://changed.example.com"
	if c.ServiceBaseURLs["auth"] != "https://auth.example.com" ||
		c.ServiceBaseURLs["products"] != "https://products.example.com/api" {
		t.Errorf("service base URLs = %v", c.ServiceBaseURLs)
	}
	transport, ok := c.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport = %T", c.Transport)
	}
	proxyReq, _ := http.NewRequest("GET", "http://target.example", nil)
	proxyURL, err := transport.Proxy(proxyReq)
	if err != nil || proxyURL == nil || proxyURL.String() != cfg.Proxy {
		t.Errorf("proxy = %v, %v", proxyURL, err)
	}
	if transport.TLSClientConfig == nil || !transport.TLSClientConfig.InsecureSkipVerify {
		t.Errorf("tls config = %+v", transport.TLSClientConfig)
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

func TestConfigErrorSurfacesInBaseURLError(t *testing.T) {
	SetBaseURLResolver(nil)
	c := &Client{ConfigError: errors.New("bad yaml: line 2")}
	_, err := c.resolveBaseURL(context.Background(), "")
	if err == nil || !strings.Contains(err.Error(), "bad yaml") {
		t.Fatalf("error = %v, want the config error included", err)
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
		{"huge seconds", http.Header{"Retry-After": {"99999999999999"}}, maxRetryAfter, true},
		{"far date", http.Header{"Retry-After": {now.Add(1000 * time.Hour).Format(http.TimeFormat)}}, maxRetryAfter, true},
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

func TestProxyFuncRejectsInvalid(t *testing.T) {
	req, err := http.NewRequest("GET", "http://target.example", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proxyFunc("://bad")(req); err == nil {
		t.Error("invalid proxy must error instead of silently using the environment proxy")
	}
	if proxyFunc("") != nil {
		t.Error("empty proxy must keep environment proxy settings")
	}
}

func TestClientTLSAndProxy(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := quietClient()
	// The httptest TLS server uses a self-signed certificate.
	c.Transport = NewTransport(&tls.Config{InsecureSkipVerify: true}, nil, &config.HTTPTransportConfig{})
	req, _ := http.NewRequest("GET", srv.URL, nil)
	resp := c.do(req, false)
	if resp.Error != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("TLS request = %d, %v", resp.StatusCode, resp.Error)
	}

	proxyURL, _ := url.Parse("http://proxy.example:8080")
	transport := NewTransport(nil, http.ProxyURL(proxyURL), &config.HTTPTransportConfig{})
	target, _ := http.NewRequest("GET", "http://target.example", nil)
	got, err := transport.Proxy(target)
	if err != nil || got == nil || got.String() != proxyURL.String() {
		t.Errorf("proxy = %v, %v", got, err)
	}
	if NewTransport(nil, nil, &config.HTTPTransportConfig{}).Proxy == nil {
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
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var cancelOnce sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		// Cancel once the first attempt has been received: the retry backoff
		// must observe it instead of sleeping for an hour. No wall-clock race.
		cancelOnce.Do(cancel)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := quietClient()
	c.Retry = RetryPolicy{Max: 3, Base: time.Hour, MaxDelay: time.Hour}
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL, nil)
	resp := c.do(req, false)
	if resp.Error == nil || !errors.Is(resp.Error, context.Canceled) {
		t.Fatalf("retry context error = %v", resp.Error)
	}
	if hits.Load() != 1 {
		t.Errorf("hits = %d, want 1 before backoff cancelled", hits.Load())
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
	transport := NewTransport(nil, nil, &config.HTTPTransportConfig{})
	if transport == nil || transport.Proxy == nil {
		t.Errorf("fallback transport = %+v", transport)
	}
	// When no transport config is provided, MaxIdleConnsPerHost should be 10
	// (the v1.4.0 default; Go's zero default of 2 throttles parallel requests).
	if transport.MaxIdleConnsPerHost != 10 {
		t.Errorf("MaxIdleConnsPerHost = %d, want 10", transport.MaxIdleConnsPerHost)
	}
}

func labeledServer(t *testing.T, label string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(label + ":" + r.URL.Path))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestClientResolvesServiceBaseURLs(t *testing.T) {
	authSrv := labeledServer(t, "auth")
	productsSrv := labeledServer(t, "products")
	fallbackSrv := labeledServer(t, "fallback")

	previous := state.CurrentStepRef()
	t.Cleanup(func() { state.SetCurrentStepRef(previous) })
	state.SetCurrentStepRef(state.StepRef{Service: "auth"})

	c := quietClient()
	c.BaseURL = fallbackSrv.URL
	c.ServiceBaseURLs = map[string]string{
		"auth":     authSrv.URL,
		"products": productsSrv.URL,
	}

	req, _ := http.NewRequest("GET", "/items?x=1", nil)
	resp := c.do(req, false)
	if resp.Error != nil || string(resp.RawBody) != "auth:/items" {
		t.Fatalf("service URL response = %q, %v", resp.RawBody, resp.Error)
	}

	ctx := WithService(context.Background(), "products")
	req, _ = http.NewRequestWithContext(ctx, "GET", "/items", nil)
	resp = c.do(req, false)
	if resp.Error != nil || string(resp.RawBody) != "products:/items" {
		t.Fatalf("context service response = %q, %v", resp.RawBody, resp.Error)
	}

	state.SetCurrentStepRef(state.StepRef{Service: "unknown"})
	req, _ = http.NewRequest("GET", "/items", nil)
	resp = c.do(req, false)
	if resp.Error != nil || string(resp.RawBody) != "fallback:/items" {
		t.Fatalf("global fallback response = %q, %v", resp.RawBody, resp.Error)
	}
}

func TestClientBaseURLResolverPrecedence(t *testing.T) {
	packageSrv := labeledServer(t, "package")
	clientSrv := labeledServer(t, "client")
	staticSrv := labeledServer(t, "static")
	globalSrv := labeledServer(t, "global")
	absSrv := labeledServer(t, "absolute")

	previous := state.CurrentStepRef()
	t.Cleanup(func() { state.SetCurrentStepRef(previous) })
	SetBaseURLResolver(nil)
	t.Cleanup(func() { SetBaseURLResolver(nil) })
	state.SetCurrentStepRef(state.StepRef{Service: "auth"})

	type ctxKey struct{}
	packageCalls := 0
	clientCalls := 0
	gotService := ""
	gotMarker := any(nil)
	SetBaseURLResolver(func(ctx context.Context, service string) (string, error) {
		packageCalls++
		gotService = service
		gotMarker = ctx.Value(ctxKey{})
		return packageSrv.URL, nil
	})

	c := quietClient()
	c.BaseURL = globalSrv.URL
	c.ServiceBaseURLs = map[string]string{"auth": staticSrv.URL}

	ctx := context.WithValue(context.Background(), ctxKey{}, "marker")
	ctx = WithService(ctx, "products")
	req, _ := http.NewRequestWithContext(ctx, "GET", "/items", nil)
	resp := c.do(req, false)
	if resp.Error != nil || string(resp.RawBody) != "package:/items" {
		t.Fatalf("package resolver response = %q, %v", resp.RawBody, resp.Error)
	}
	if packageCalls != 1 || gotService != "products" || gotMarker != "marker" {
		t.Errorf("resolver calls=%d service=%q marker=%v", packageCalls, gotService, gotMarker)
	}

	absReq, _ := http.NewRequestWithContext(ctx, "GET", absSrv.URL+"/abs", nil)
	resp = c.do(absReq, false)
	if resp.Error != nil || string(resp.RawBody) != "absolute:/abs" {
		t.Fatalf("absolute response = %q, %v", resp.RawBody, resp.Error)
	}
	if packageCalls != 1 {
		t.Errorf("absolute URL invoked resolver: calls=%d", packageCalls)
	}

	c.BaseURLResolver = func(ctx context.Context, service string) (string, error) {
		clientCalls++
		if service != "products" {
			t.Errorf("client resolver service = %q", service)
		}
		return clientSrv.URL, nil
	}
	req, _ = http.NewRequestWithContext(ctx, "GET", "/items", nil)
	resp = c.do(req, false)
	if resp.Error != nil || string(resp.RawBody) != "client:/items" {
		t.Fatalf("client resolver response = %q, %v", resp.RawBody, resp.Error)
	}
	if clientCalls != 1 || packageCalls != 1 {
		t.Errorf("clientCalls=%d packageCalls=%d", clientCalls, packageCalls)
	}
}

func TestClientBaseURLResolverFallbackAndErrors(t *testing.T) {
	packageSrv := labeledServer(t, "package")
	staticSrv := labeledServer(t, "static")
	globalSrv := labeledServer(t, "global")

	previous := state.CurrentStepRef()
	t.Cleanup(func() { state.SetCurrentStepRef(previous) })
	SetBaseURLResolver(nil)
	t.Cleanup(func() { SetBaseURLResolver(nil) })
	state.SetCurrentStepRef(state.StepRef{Service: "auth"})

	c := quietClient()
	c.BaseURL = globalSrv.URL
	c.ServiceBaseURLs = map[string]string{"auth": staticSrv.URL}

	c.BaseURLResolver = func(context.Context, string) (string, error) { return "", nil }
	SetBaseURLResolver(func(context.Context, string) (string, error) { return packageSrv.URL, nil })
	req, _ := http.NewRequest("GET", "/items", nil)
	resp := c.do(req, false)
	if resp.Error != nil || string(resp.RawBody) != "package:/items" {
		t.Fatalf("empty client resolver should fall through to package hook: %q, %v", resp.RawBody, resp.Error)
	}
	c.BaseURLResolver = nil

	SetBaseURLResolver(func(context.Context, string) (string, error) { return "", nil })
	req, _ = http.NewRequest("GET", "/items", nil)
	resp = c.do(req, false)
	if resp.Error != nil || string(resp.RawBody) != "static:/items" {
		t.Fatalf("empty resolver should fall through to static URL: %q, %v", resp.RawBody, resp.Error)
	}

	state.SetCurrentStepRef(state.StepRef{Service: "unknown"})
	req, _ = http.NewRequest("GET", "/items", nil)
	resp = c.do(req, false)
	if resp.Error != nil || string(resp.RawBody) != "global:/items" {
		t.Fatalf("empty resolver should fall through to global URL: %q, %v", resp.RawBody, resp.Error)
	}

	resolverErr := errors.New("catalog down")
	state.SetCurrentStepRef(state.StepRef{Service: "auth"})
	SetBaseURLResolver(func(context.Context, string) (string, error) { return "", resolverErr })
	req, _ = http.NewRequest("GET", "/items", nil)
	resp = c.do(req, false)
	if resp.Error == nil || !errors.Is(resp.Error, resolverErr) || !strings.Contains(resp.Error.Error(), `service "auth"`) {
		t.Fatalf("resolver error = %v", resp.Error)
	}

	SetBaseURLResolver(func(context.Context, string) (string, error) { return "not-a-url", nil })
	req, _ = http.NewRequest("GET", "/items", nil)
	resp = c.do(req, false)
	if resp.Error == nil || !strings.Contains(resp.Error.Error(), "base URL") {
		t.Fatalf("invalid resolver URL error = %v", resp.Error)
	}

	SetBaseURLResolver(func(context.Context, string) (string, error) { return "", nil })
	c.BaseURL = ""
	c.ServiceBaseURLs = nil
	req, _ = http.NewRequest("GET", "/items", nil)
	resp = c.do(req, false)
	if resp.Error == nil || !strings.Contains(resp.Error.Error(), `service "auth"`) {
		t.Fatalf("missing service base URL error = %v", resp.Error)
	}

	state.SetCurrentStepRef(state.StepRef{})
	req, _ = http.NewRequest("GET", "/items", nil)
	resp = c.do(req, false)
	if resp.Error == nil || !strings.Contains(resp.Error.Error(), "no base URL") {
		t.Fatalf("missing base URL error = %v", resp.Error)
	}
}

func TestClientDryRunSkipsBaseURLResolution(t *testing.T) {
	previous := state.CurrentStepRef()
	t.Cleanup(func() { state.SetCurrentStepRef(previous) })
	SetBaseURLResolver(nil)
	t.Cleanup(func() { SetBaseURLResolver(nil) })
	state.SetCurrentStepRef(state.StepRef{Service: "auth"})

	calls := 0
	SetBaseURLResolver(func(context.Context, string) (string, error) {
		calls++
		return "http://should-not-be-used.example", nil
	})

	c := &Client{Log: false}
	req, _ := http.NewRequest("GET", "/items?token=secret", nil)
	resp := c.do(req, true)
	if resp.Error != nil || calls != 0 {
		t.Fatalf("dry-run error=%v resolver calls=%d", resp.Error, calls)
	}
	if req.URL.String() != "/items?token=secret" {
		t.Errorf("dry-run mutated URL to %q", req.URL.String())
	}
}

func TestClientMaxBodyBytesOption(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))
	defer srv.Close()

	c := quietClient()
	c.MaxBodyBytes = 4
	req, _ := http.NewRequest("GET", srv.URL, nil)
	resp := c.do(req, false)
	if resp.Error != nil || string(resp.RawBody) != "0123" || !resp.Truncated {
		t.Fatalf("capped body = %q truncated=%v err=%v", resp.RawBody, resp.Truncated, resp.Error)
	}
}

func TestClientTimeoutCoversBaseURLResolver(t *testing.T) {
	c := quietClient()
	c.Timeout = 20 * time.Millisecond
	c.BaseURLResolver = func(ctx context.Context, service string) (string, error) {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Second):
			return "", errors.New("resolver context had no deadline")
		}
	}
	req, _ := http.NewRequest("GET", "/items", nil)
	resp := c.do(req, false)
	if resp.Error == nil || !errors.Is(resp.Error, context.DeadlineExceeded) {
		t.Fatalf("resolver timeout error = %v", resp.Error)
	}
}

func TestDefaultClientSingleton(t *testing.T) {
	if DefaultClient() != DefaultClient() {
		t.Error("DefaultClient should return the same client")
	}
	CloseHTTPConnections()
}

func TestPickServiceHostLowestPriorityWins(t *testing.T) {
	c := &Client{ServiceHosts: []ServiceHost{
		{Name: "billing", BaseURL: "https://b1.example.com", Priority: 5},
		{Name: "billing", BaseURL: "https://b2.example.com", Priority: 1},
		{Name: "billing", BaseURL: "https://b3.example.com", Priority: 3},
		{Name: "other", BaseURL: "https://o.example.com", Priority: 0},
	}}
	host, ok := c.pickServiceHost("billing")
	if !ok {
		t.Fatal("pickServiceHost(billing) not found")
	}
	if host.BaseURL != "https://b2.example.com" {
		t.Errorf("picked %q, want https://b2.example.com (lowest priority wins)", host.BaseURL)
	}
	// Ties keep declaration order (first wins).
	c2 := &Client{ServiceHosts: []ServiceHost{
		{Name: "billing", BaseURL: "https://first.example.com", Priority: 2},
		{Name: "billing", BaseURL: "https://second.example.com", Priority: 2},
	}}
	host, ok = c2.pickServiceHost("billing")
	if !ok || host.BaseURL != "https://first.example.com" {
		t.Errorf("tie-break picked %q, want first declared", host.BaseURL)
	}
}

func TestClientResolvesServiceHostsByPriority(t *testing.T) {
	srv := labeledServer(t, "b2")
	// Point the winning (lowest-priority) host at the test server.
	c := quietClient()
	c.ServiceHosts = []ServiceHost{
		{Name: "billing", BaseURL: "https://unreachable.invalid", Priority: 5},
		{Name: "billing", BaseURL: srv.URL, Priority: 1},
	}
	req, _ := http.NewRequest("GET", "/health", nil)
	req = req.WithContext(WithService(context.Background(), "billing"))
	resp := c.do(req, false)
	if resp.Error != nil {
		t.Fatalf("do() error: %v", resp.Error)
	}
	if got := string(resp.RawBody); got != "b2:/health" {
		t.Errorf("body = %q, want b2:/health (lowest-priority host must win)", got)
	}
}

func TestHostTimeoutMatchesBaseURL(t *testing.T) {
	c := &Client{ServiceHosts: []ServiceHost{
		{Name: "billing", BaseURL: "https://b1.example.com", Timeout: 2 * time.Second, Priority: 1},
		{Name: "other", BaseURL: "https://o.example.com", Timeout: 5 * time.Second},
	}}
	if got := c.hostTimeout("https://b1.example.com"); got != 2*time.Second {
		t.Errorf("hostTimeout(billing) = %v, want 2s", got)
	}
	if got := c.hostTimeout("https://none.example.com"); got != 0 {
		t.Errorf("hostTimeout(unknown) = %v, want 0", got)
	}
}
