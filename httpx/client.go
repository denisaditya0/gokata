package httpx

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/httpx/response"
	"github.com/denisaditya0/gokata/state"
)

const (
	defaultRetryBase   = 250 * time.Millisecond
	defaultRetryMax    = 5 * time.Second
	defaultRetryJitter = 0.2
	// maxRetryAfter caps a server's Retry-After so a bad header cannot overflow
	// the duration or park a run for longer than a day.
	maxRetryAfter = 24 * time.Hour
)

// RetryPolicy controls automatic retries. Only idempotent methods are retried,
// on 429/5xx responses or transport errors. A Retry-After header wins over the
// exponential backoff.
type RetryPolicy struct {
	Max      int
	Base     time.Duration
	MaxDelay time.Duration
	Jitter   float64
}

func (p RetryPolicy) shouldRetryStatus(method string, status int) bool {
	if p.Max <= 0 || !idempotent(method) {
		return false
	}
	return status == http.StatusTooManyRequests || status >= 500
}

func (p RetryPolicy) shouldRetryError(method string) bool {
	return p.Max > 0 && idempotent(method)
}

func (p RetryPolicy) delay(attempt int, retryAfter time.Duration, hasRetryAfter bool) time.Duration {
	if hasRetryAfter {
		return retryAfter
	}
	base := p.Base
	if base <= 0 {
		base = defaultRetryBase
	}
	limit := p.MaxDelay
	if limit <= 0 {
		limit = defaultRetryMax
	}
	d := base
	for i := 0; i < attempt && d < limit; i++ {
		d *= 2
	}
	if d > limit {
		d = limit
	}
	if p.Jitter > 0 {
		jitter := p.Jitter
		if jitter > 1 {
			jitter = 1
		}
		d = time.Duration(float64(d) * (1 + (rand.Float64()*2-1)*jitter))
	}
	return d
}

func idempotent(method string) bool {
	switch strings.ToUpper(method) {
	case http.MethodGet, http.MethodHead, http.MethodPut, http.MethodDelete, http.MethodOptions, http.MethodTrace:
		return true
	}
	return false
}

// retryAfterDuration parses Retry-After as delay-seconds or an HTTP date. The
// boolean reports whether the header carried a valid value (including zero).
func retryAfterDuration(header http.Header, now time.Time) (time.Duration, bool) {
	if header == nil {
		return 0, false
	}
	value := strings.TrimSpace(header.Get("Retry-After"))
	if value == "" {
		return 0, false
	}
	if seconds, err := strconv.Atoi(value); err == nil {
		if seconds < 0 {
			return 0, false
		}
		if int64(seconds) > int64(maxRetryAfter/time.Second) {
			return maxRetryAfter, true
		}
		return time.Duration(seconds) * time.Second, true
	}
	if when, err := http.ParseTime(value); err == nil {
		d := when.Sub(now)
		if d <= 0 {
			return 0, true
		}
		if d > maxRetryAfter {
			d = maxRetryAfter
		}
		return d, true
	}
	return 0, false
}

// BaseURLResolver maps a service name to a base URL. An empty URL falls
// through to the next base URL source; an error stops the request.
type BaseURLResolver func(ctx context.Context, service string) (string, error)

var (
	resolverMu      sync.RWMutex
	baseURLResolver BaseURLResolver
)

// SetBaseURLResolver installs the process-wide dynamic base URL lookup.
func SetBaseURLResolver(resolver BaseURLResolver) {
	resolverMu.Lock()
	baseURLResolver = resolver
	resolverMu.Unlock()
}

func currentBaseURLResolver() BaseURLResolver {
	resolverMu.RLock()
	defer resolverMu.RUnlock()
	return baseURLResolver
}

type serviceContextKey struct{}

// WithService overrides the service name used for base URL resolution on
// requests made with this context.
func WithService(ctx context.Context, service string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, serviceContextKey{}, service)
}

// ServiceHost represents a service host configuration.
type ServiceHost struct {
	Name     string
	BaseURL  string
	Timeout  time.Duration
	Priority int
}

func requestService(ctx context.Context) string {
	if ctx != nil {
		if service, ok := ctx.Value(serviceContextKey{}).(string); ok {
			return service
		}
	}
	return state.CurrentStepRef().Service
}

// Client sends HTTP requests with retry, timeout, TLS/proxy, cookie jar and
// signing policy. Build one with NewClient.
type Client struct {
	BaseURL         string
	ServiceBaseURLs map[string]string
	ServiceHosts    []ServiceHost
	BaseURLResolver BaseURLResolver
	Timeout         time.Duration
	Retry           RetryPolicy
	MaxBodyBytes    int64
	Transport       http.RoundTripper
	Jar             http.CookieJar
	Log             bool
	Sign            func(*http.Request) error
	// ConfigError is why gokata.yml fell back to defaults, if it did. It is
	// appended to base URL errors so a broken config is not reported as a
	// missing base_url.
	ConfigError error
}

// NewClient maps gokata.yml settings onto a Client. Missing options keep their
// defaults; a nil config uses all defaults.
func NewClient(cfg *config.Config) *Client {
	if cfg == nil {
		cfg = &config.Config{}
	}
	client := &Client{
		BaseURL: cfg.BaseURL,
		Timeout: parseTimeout(cfg.Timeout),
		Retry: RetryPolicy{
			Max:      cfg.Retry,
			Base:     parsePositiveDuration(cfg.RetryBase, defaultRetryBase),
			MaxDelay: parsePositiveDuration(cfg.RetryMaxDelay, defaultRetryMax),
			Jitter:   defaultRetryJitter,
		},
		MaxBodyBytes: cfg.MaxBodyBytes,
		Transport:    NewTransport(cfg.TLSClientConfig(), proxyFunc(cfg.Proxy), &cfg.HTTPTransport),
		Log:          cfg.HTTPLogEnabled(),
	}
	if cfg.RetryJitter != nil {
		client.Retry.Jitter = *cfg.RetryJitter
	}
	if client.MaxBodyBytes <= 0 {
		client.MaxBodyBytes = response.MaxBodyBytes
	}
	if cfg.Cookies {
		jar, err := cookiejar.New(nil)
		if err == nil {
			client.Jar = jar
		}
	}

	// Copy service base URLs
	if len(cfg.ServiceBaseURLs) > 0 {
		client.ServiceBaseURLs = make(map[string]string, len(cfg.ServiceBaseURLs))
		for service, base := range cfg.ServiceBaseURLs {
			client.ServiceBaseURLs[service] = base
		}
	}

	// Copy service hosts
	if len(cfg.ServiceHosts) > 0 {
		client.ServiceHosts = make([]ServiceHost, len(cfg.ServiceHosts))
		for i, host := range cfg.ServiceHosts {
			client.ServiceHosts[i] = ServiceHost{
				Name:     host.Name,
				BaseURL:  host.BaseURL,
				Timeout:  parseTimeout(host.Timeout),
				Priority: host.Priority,
			}
		}
	}

	return client
}

func proxyFunc(raw string) func(*http.Request) (*url.URL, error) {
	if raw == "" {
		return nil
	}
	proxyURL, err := url.Parse(raw)
	if err != nil || proxyURL.Hostname() == "" {
		// Fail the request instead of silently falling back to an environment
		// proxy the operator did not ask for.
		return func(*http.Request) (*url.URL, error) {
			return nil, fmt.Errorf("httpx: invalid proxy %q", raw)
		}
	}
	proxyURL.Scheme = strings.ToLower(proxyURL.Scheme)
	return http.ProxyURL(proxyURL)
}

// NewTransport clones http.DefaultTransport and applies TLS and proxy. A nil
// proxy keeps the environment proxy settings; nil tlsConfig keeps defaults.
func NewTransport(tlsConfig *tls.Config, proxy func(*http.Request) (*url.URL, error), transportConfig *config.HTTPTransportConfig) *http.Transport {
	var transport *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = base.Clone()
	} else {
		transport = &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          100,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: time.Second,
		}
	}

	// Apply transport configuration if provided
	if transportConfig != nil {
		if transportConfig.MaxIdleConns > 0 {
			transport.MaxIdleConns = transportConfig.MaxIdleConns
		}
		if d, err := time.ParseDuration(transportConfig.IdleConnTimeout); err == nil && d > 0 {
			transport.IdleConnTimeout = d
		}
		if d, err := time.ParseDuration(transportConfig.TLSHandshakeTimeout); err == nil && d > 0 {
			transport.TLSHandshakeTimeout = d
		}
		if d, err := time.ParseDuration(transportConfig.ExpectContinueTimeout); err == nil && d > 0 {
			transport.ExpectContinueTimeout = d
		}
		if transportConfig.MaxIdleConnsPerHost > 0 {
			transport.MaxIdleConnsPerHost = transportConfig.MaxIdleConnsPerHost
		}
	}
	// Default for per-host idle connections when not configured. Restores the
	// v1.4.0 behavior; Go's zero default of 2 throttles parallel requests.
	if transportConfig == nil || transportConfig.MaxIdleConnsPerHost <= 0 {
		transport.MaxIdleConnsPerHost = 10
	}

	if tlsConfig != nil {
		transport.TLSClientConfig = tlsConfig
	}
	if proxy != nil {
		transport.Proxy = proxy
	}
	return transport
}

func (c *Client) transport() http.RoundTripper {
	if c.Transport != nil {
		return c.Transport
	}
	return http.DefaultTransport
}

// CloseIdleConnections closes idle connections held by the client transport.
func (c *Client) CloseIdleConnections() {
	if closer, ok := c.transport().(interface{ CloseIdleConnections() }); ok {
		closer.CloseIdleConnections()
	}
}

func consolef(format string, args ...any) {
	_, _ = fmt.Fprintf(state.Console(), format, args...)
}

// Do sends req. Absolute URLs are sent as-is; relative URLs resolve through
// the client resolver, service map, or BaseURL in that order. It honors
// req.Context(), applies Timeout only when that context has no deadline, and
// stubs the request during a non-real run without resolving the URL.
func (c *Client) Do(req *http.Request) *response.Response {
	return c.do(req, state.Recording())
}

func (c *Client) do(req *http.Request, dryRun bool) *response.Response {
	if req == nil || req.URL == nil {
		return &response.Response{Error: fmt.Errorf("httpx: request has no URL")}
	}
	// One environment snapshot per exchange: redaction scans os.Environ().
	redactor := events.NewRedactor()
	if dryRun {
		// Non-real run: no network. Return an empty stub for the request and
		// proceed so validators still run and *record* their assertions.
		if c.Log {
			consolef("    ▷ (dry-run) %s %s\n", req.Method, redactor.URL(req.URL.String()))
		}
		return &response.Response{StatusCode: 0, Header: http.Header{}, Body: map[string]any{}}
	}
	ctx := req.Context()
	if c.Timeout > 0 {
		if _, ok := ctx.Deadline(); !ok {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, c.Timeout)
			defer cancel()
		}
	}
	req = req.WithContext(ctx)
	if !req.URL.IsAbs() {
		resolved, err := c.resolveRequestURL(req)
		if err != nil {
			return &response.Response{Error: err}
		}
		req.URL = resolved
		// Per-host deadline: tighten the context when the winning service host
		// declares a timeout shorter than the client timeout (or when the
		// client has none).
		if host := c.hostTimeout(req.URL.String()); host > 0 {
			if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > host {
				hctx, hcancel := context.WithTimeout(req.Context(), host)
				defer hcancel()
				req = req.WithContext(hctx)
			}
		}
	}
	if c.Sign != nil {
		if err := c.Sign(req); err != nil {
			return &response.Response{Error: fmt.Errorf("httpx: sign request: %w", err)}
		}
	}

	// Read the request body once so logs and retries see the same bytes.
	var reqBodyBytes []byte
	var reqBody interface{}
	hasBody := req.Body != nil
	if hasBody {
		var readErr error
		reqBodyBytes, readErr = io.ReadAll(req.Body)
		_ = req.Body.Close()
		if readErr != nil {
			return &response.Response{Error: fmt.Errorf("httpx: read request body: %w", readErr)}
		}
		req.Body = io.NopCloser(bytes.NewBuffer(reqBodyBytes))
		if len(reqBodyBytes) > 0 {
			json.Unmarshal(reqBodyBytes, &reqBody)
		}
	}

	if c.Log {
		consolef("    ▶ %s %s\n", req.Method, redactor.URL(req.URL.String()))
		if len(reqBodyBytes) > 0 {
			consolef("      Request: %s\n", redactJSON(redactor, reqBody, reqBodyBytes))
		}
	}

	httpClient := &http.Client{Transport: c.transport(), Jar: c.Jar}
	attempts := c.Retry.Max + 1
	if attempts < 1 {
		attempts = 1
	}

	start := time.Now()
	var resp *http.Response
	var err error
	var retryAfter time.Duration
	var hasRetryAfter bool
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			if hasBody {
				req.Body = io.NopCloser(bytes.NewBuffer(reqBodyBytes))
			}
			wait := c.Retry.delay(attempt-1, retryAfter, hasRetryAfter)
			retryAfter, hasRetryAfter = 0, false
			if c.Log {
				consolef("      ↻ Retry %d/%d in %s\n", attempt, c.Retry.Max, wait.Round(time.Millisecond))
			}
			if waitErr := sleepContext(ctx, wait); waitErr != nil {
				err = waitErr
				resp = nil
				break
			}
		}
		resp, err = httpClient.Do(req)
		if err != nil {
			if attempt+1 < attempts && c.Retry.shouldRetryError(req.Method) {
				continue
			}
			break
		}
		if attempt+1 < attempts && c.Retry.shouldRetryStatus(req.Method, resp.StatusCode) {
			retryAfter, hasRetryAfter = retryAfterDuration(resp.Header, time.Now())
			drainBody(resp.Body)
			resp = nil
			continue
		}
		break
	}
	if err != nil {
		if c.Log {
			consolef("      ✗ Error: %s\n", redactor.Text(err.Error()))
		}
		return &response.Response{Error: err}
	}
	defer resp.Body.Close()

	limit := c.MaxBodyBytes
	if limit <= 0 {
		limit = response.MaxBodyBytes
	}
	rawBody, truncated, readErr := readBody(resp.Body, limit)
	duration := time.Since(start)
	result := response.New(resp.StatusCode, resp.Header, rawBody, duration, truncated)
	if readErr != nil {
		result.Error = readErr
		if c.Log {
			consolef("      ✗ Error: %s\n", redactor.Text(readErr.Error()))
		}
		return result
	}

	if c.Log {
		consolef("    ◀ %d (%s)\n", resp.StatusCode, duration.Round(time.Millisecond))
		display := redactJSON(redactor, result.Body, rawBody)
		if len(display) > 0 && len(display) < 500 {
			consolef("      Response: %s\n", display)
		} else if len(display) >= 500 {
			consolef("      Response: %s...\n", display[:200])
		}
	}

	// Structured log for report — redacted at the boundary (§5.3).
	logEntry := StepLog{
		Step:     state.CurrentStep(),
		Method:   req.Method,
		URL:      redactor.URL(req.URL.String()),
		Request:  redactor.Value(reqBody),
		Status:   resp.StatusCode,
		Response: redactor.Value(result.Body),
		Duration: duration.Round(time.Millisecond).String(),
	}
	scenarioLogs = appendScenarioLog(logEntry)
	events.EmitEvent(events.EventHTTP, logEntry)

	return result
}

func (c *Client) resolveRequestURL(req *http.Request) (*url.URL, error) {
	ctx := req.Context()
	service := requestService(ctx)
	base, err := c.resolveBaseURL(ctx, service)
	if err != nil {
		return nil, err
	}
	if err := validateResolvedBaseURL(base); err != nil {
		if service == "" {
			return nil, fmt.Errorf("httpx: base URL: %w", err)
		}
		return nil, fmt.Errorf("httpx: base URL for service %q: %w", service, err)
	}
	target, err := resolveURL(base, req.URL.String())
	if err != nil {
		return nil, fmt.Errorf("httpx: resolve %q: %w", req.URL.String(), err)
	}
	resolved, err := url.Parse(target)
	if err != nil {
		return nil, fmt.Errorf("httpx: resolve %q: %w", req.URL.String(), err)
	}
	return resolved, nil
}

func (c *Client) resolveBaseURL(ctx context.Context, service string) (string, error) {
	if c.BaseURLResolver != nil {
		base, err := callBaseURLResolver(ctx, c.BaseURLResolver, service)
		if err != nil {
			return "", err
		}
		if base != "" {
			return base, nil
		}
	}
	if resolver := currentBaseURLResolver(); resolver != nil {
		base, err := callBaseURLResolver(ctx, resolver, service)
		if err != nil {
			return "", err
		}
		if base != "" {
			return base, nil
		}
	}

	// Check service hosts first (higher priority than ServiceBaseURLs).
	// Entries sharing a name form a failover group ordered by priority
	// (lowest wins); ties keep declaration order.
	if service != "" {
		if host, ok := c.pickServiceHost(service); ok {
			return host.BaseURL, nil
		}
	}

	if service != "" {
		if base := c.ServiceBaseURLs[service]; base != "" {
			return base, nil
		}
	}
	if c.BaseURL != "" {
		return c.BaseURL, nil
	}
	hint := c.configHint()
	if service != "" {
		return "", fmt.Errorf("httpx: no base URL for service %q: set base_url, service_base_urls, service_hosts, or a base URL resolver%s", service, hint)
	}
	return "", fmt.Errorf("httpx: no base URL for relative request: set base_url, service_base_urls, service_hosts, or a base URL resolver%s", hint)
}

func (c *Client) configHint() string {
	if c.ConfigError == nil {
		return ""
	}
	return fmt.Sprintf(" (gokata.yml: %v)", c.ConfigError)
}

// pickServiceHost returns the winning host for a service: among the entries
// sharing its name, the lowest Priority wins; ties keep declaration order.
func (c *Client) pickServiceHost(service string) (ServiceHost, bool) {
	var best ServiceHost
	found := false
	for _, host := range c.ServiceHosts {
		if host.Name != service {
			continue
		}
		if !found || host.Priority < best.Priority {
			best = host
			found = true
		}
	}
	return best, found
}

// hostTimeout returns the per-host request deadline for the resolved base URL,
// or 0 when no matching host declares one.
func (c *Client) hostTimeout(base string) time.Duration {
	for _, host := range c.ServiceHosts {
		if host.BaseURL == base && host.Timeout > 0 {
			return host.Timeout
		}
	}
	return 0
}

func callBaseURLResolver(ctx context.Context, resolver BaseURLResolver, service string) (string, error) {
	base, err := resolver(ctx, service)
	if err != nil {
		if service == "" {
			return "", fmt.Errorf("httpx: resolve base URL: %w", err)
		}
		return "", fmt.Errorf("httpx: resolve base URL for service %q: %w", service, err)
	}
	return base, nil
}

func validateResolvedBaseURL(base string) error {
	parsed, err := url.Parse(base)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return fmt.Errorf("must be an absolute http(s) URL")
	}
	if parsed.User != nil {
		return fmt.Errorf("must not contain credentials")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("must not contain a query or fragment")
	}
	return nil
}

func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// drainBody reads a small remainder so the connection can be reused, then closes.
func drainBody(body io.ReadCloser) {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, 4<<10))
	body.Close()
}
