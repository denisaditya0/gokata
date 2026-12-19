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
	"net/url"
	"strconv"
	"strings"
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
		return time.Duration(seconds) * time.Second, true
	}
	if when, err := http.ParseTime(value); err == nil {
		if d := when.Sub(now); d > 0 {
			return d, true
		}
		return 0, true
	}
	return 0, false
}

// Client sends HTTP requests with retry, timeout, TLS/proxy, cookie jar and
// signing policy. Build one with NewClient.
type Client struct {
	BaseURL   string
	Timeout   time.Duration
	Retry     RetryPolicy
	Transport http.RoundTripper
	Jar       http.CookieJar
	Log       bool
	Sign      func(*http.Request) error
}

// NewClient maps gokata.yml settings onto a Client with default retry backoff
// and a transport that honors environment proxy settings.
func NewClient(cfg *config.Config) *Client {
	if cfg == nil {
		cfg = &config.Config{}
	}
	base := cfg.BaseURL
	if base == "" {
		base = defaultBaseURL
	}
	return &Client{
		BaseURL: base,
		Timeout: parseTimeout(cfg.Timeout),
		Retry: RetryPolicy{
			Max:      cfg.Retry,
			Base:     defaultRetryBase,
			MaxDelay: defaultRetryMax,
			Jitter:   defaultRetryJitter,
		},
		Transport: NewTransport(nil, nil),
		Log:       true,
	}
}

// NewTransport clones http.DefaultTransport and applies TLS and proxy. A nil
// proxy keeps the environment proxy settings; nil tlsConfig keeps defaults.
func NewTransport(tlsConfig *tls.Config, proxy func(*http.Request) (*url.URL, error)) *http.Transport {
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
	transport.MaxIdleConnsPerHost = 10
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

// Do sends req, resolving a relative URL against BaseURL. It honors
// req.Context(), applies Timeout only when that context has no deadline, and
// stubs the request during a non-real run.
func (c *Client) Do(req *http.Request) *response.Response {
	return c.do(req, state.Recording())
}

func (c *Client) do(req *http.Request, dryRun bool) *response.Response {
	if req == nil || req.URL == nil {
		return &response.Response{Error: fmt.Errorf("httpx: request has no URL")}
	}
	if !req.URL.IsAbs() {
		if c.BaseURL == "" {
			return &response.Response{Error: fmt.Errorf("httpx: relative url %q requires a base URL", req.URL.String())}
		}
		target, err := resolveURL(c.BaseURL, req.URL.String())
		if err != nil {
			return &response.Response{Error: fmt.Errorf("httpx: resolve %q: %w", req.URL.String(), err)}
		}
		resolved, err := url.Parse(target)
		if err != nil {
			return &response.Response{Error: fmt.Errorf("httpx: resolve %q: %w", req.URL.String(), err)}
		}
		req.URL = resolved
	}
	if dryRun {
		// Non-real run: no network. Return an empty stub for the request and
		// proceed so validators still run and *record* their assertions.
		consolef("    ▷ (dry-run) %s %s\n", req.Method, events.RedactURL(req.URL.String()))
		return &response.Response{StatusCode: 0, Header: http.Header{}, Body: map[string]any{}}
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
		consolef("    ▶ %s %s\n", req.Method, events.RedactURL(req.URL.String()))
		if len(reqBodyBytes) > 0 {
			consolef("      Request: %s\n", redactJSON(reqBody, reqBodyBytes))
		}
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
			consolef("      ✗ Error: %s\n", events.RedactText(err.Error()))
		}
		return &response.Response{Error: err}
	}
	defer resp.Body.Close()

	rawBody, truncated, readErr := readBody(resp.Body, response.MaxBodyBytes)
	duration := time.Since(start)
	result := response.New(resp.StatusCode, resp.Header, rawBody, duration, truncated)
	if readErr != nil {
		result.Error = readErr
		if c.Log {
			consolef("      ✗ Error: %s\n", events.RedactText(readErr.Error()))
		}
		return result
	}

	if c.Log {
		consolef("    ◀ %d (%s)\n", resp.StatusCode, duration.Round(time.Millisecond))
		display := redactJSON(result.Body, rawBody)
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
		URL:      events.RedactURL(req.URL.String()),
		Request:  events.Redact(reqBody),
		Status:   resp.StatusCode,
		Response: events.Redact(result.Body),
		Duration: duration.Round(time.Millisecond).String(),
	}
	scenarioLogs = appendScenarioLog(logEntry)
	events.EmitEvent(events.EventHTTP, logEntry)

	return result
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
