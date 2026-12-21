// Package httpx wraps net/http with the framework's policy: client, retry,
// structured logging (redacted per §5.3), and the mode-aware executor. HTTP
// response assertions live in validate.
package httpx

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/httpx/response"
)

// --- Default client ---

var (
	defaultClient     *Client
	defaultClientOnce sync.Once
)

// DefaultClient returns the client built from GetConfig. It logs requests to
// the console.
func DefaultClient() *Client {
	defaultClientOnce.Do(func() {
		defaultClient = NewClient(GetConfig())
		defaultClient.ConfigError = ConfigError()
	})
	return defaultClient
}

// ExecuteHTTPRequest sends req through DefaultClient.
func ExecuteHTTPRequest(req *http.Request) *response.Response {
	return DefaultClient().Do(req)
}

// CloseHTTPConnections closes idle connections on the default client.
func CloseHTTPConnections() {
	if defaultClient != nil {
		defaultClient.CloseIdleConnections()
	}
}

// --- URL resolution ---

// resolveURL joins a relative target to base by concatenation, keeping any
// path prefix in the base; absolute targets pass through unchanged. Exactly one
// slash separates base and target, so `https://host` + `users` cannot become
// the host `hostusers`.
func resolveURL(base, target string) (string, error) {
	ref, err := url.Parse(target)
	if err != nil {
		return "", fmt.Errorf("parse url %q: %w", target, err)
	}
	if ref.IsAbs() {
		return target, nil
	}
	base = strings.TrimSuffix(base, "/")
	switch {
	case target == "":
		return base, nil
	case strings.HasPrefix(target, "/"), strings.HasPrefix(target, "?"), strings.HasPrefix(target, "#"):
		return base + target, nil
	default:
		return base + "/" + target, nil
	}
}

// --- Redaction (§5.3) ---
//
// Values under credential-shaped keys are masked in console output and stored
// logs alike. Validators always see the real values — redaction happens only
// at the logging/emit boundary (the event stream masks at its own boundary).

// redactJSON marshals a redacted view of v for display. Non-JSON bodies are
// still passed through text redaction before reaching the console.
func redactJSON(r events.Redactor, v interface{}, raw []byte) []byte {
	if v != nil {
		if b, err := json.Marshal(r.Value(v)); err == nil {
			return b
		}
	}
	return []byte(r.Text(string(raw)))
}

// --- HTTP Executor ---

// readBody reads up to max bytes from r and reports whether the body was
// longer than the cap.
func readBody(r io.Reader, max int64) ([]byte, bool, error) {
	limit := max
	if max < math.MaxInt64 {
		limit = max + 1
	}
	data, err := io.ReadAll(io.LimitReader(r, limit))
	if err != nil {
		return nil, false, err
	}
	if int64(len(data)) > max {
		return data[:max], true, nil
	}
	return data, false, nil
}

// --- Structured Logs ---

type StepLog struct {
	Step     string      `json:"step"`
	Method   string      `json:"method"`
	URL      string      `json:"url"`
	Request  interface{} `json:"request,omitempty"`
	Status   int         `json:"status"`
	Response interface{} `json:"response,omitempty"`
	Duration string      `json:"duration"`
}

var (
	logsMu       sync.Mutex
	scenarioLogs []StepLog
)

func appendScenarioLog(entry StepLog) []StepLog {
	logsMu.Lock()
	defer logsMu.Unlock()
	scenarioLogs = append(scenarioLogs, entry)
	return scenarioLogs
}

func GetScenarioLogs() []StepLog {
	logsMu.Lock()
	defer logsMu.Unlock()
	logs := scenarioLogs
	scenarioLogs = nil
	return logs
}

func ResetScenarioLogs() {
	logsMu.Lock()
	scenarioLogs = nil
	logsMu.Unlock()
}
