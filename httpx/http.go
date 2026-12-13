// Package httpx wraps net/http with the framework's policy: request building,
// retry, structured logging (redacted per §5.3), and the mode-agnostic
// validators that route through the checks seam.
package httpx

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/denisaditya0/gokata/checks"
	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/state"
	"github.com/jmespath/go-jmespath"
	. "github.com/onsi/gomega"
)

// --- HTTP Client ---

var (
	httpClient     *http.Client
	httpClientOnce sync.Once
)

func getHTTPClient() *http.Client {
	httpClientOnce.Do(func() {
		httpClient = &http.Client{
			Timeout: GetTimeout(),
			Transport: &http.Transport{
				MaxIdleConns:        100,
				MaxIdleConnsPerHost: 10,
				IdleConnTimeout:     90 * time.Second,
			},
		}
	})
	return httpClient
}

// CloseHTTPConnections closes all idle HTTP connections
func CloseHTTPConnections() {
	if httpClient != nil {
		httpClient.CloseIdleConnections()
	}
}

// --- HTTP Response ---

type HTTPResponse struct {
	StatusCode int
	Body       map[string]interface{}
	RawBody    []byte
	Error      error
}

// --- Request Builder ---

func BuildRequest(method, endpoint string, body interface{}) *http.Request {
	url := GetConfig().BaseURL + endpoint

	var reqBody *bytes.Buffer
	if body != nil {
		data, _ := json.Marshal(body)
		reqBody = bytes.NewBuffer(data)
	} else {
		reqBody = bytes.NewBuffer(nil)
	}

	req, _ := http.NewRequest(method, url, reqBody)
	req.Header.Set("Content-Type", "application/json")
	return req
}

// --- Redaction (§5.3) ---
//
// Values under credential-shaped keys are masked in console output, the event
// stream and stored logs alike. Validators always see the real values —
// redaction happens only at the logging/emit boundary.

var sensitiveFragments = []string{
	"password", "token", "authorization", "secret", "cookie",
	"api_key", "apikey", "credential",
}

func isSensitive(key string) bool {
	lk := strings.ToLower(key)
	for _, f := range sensitiveFragments {
		if strings.Contains(lk, f) {
			return true
		}
	}
	return false
}

// redact returns a deep copy with values under sensitive keys masked.
func redact(v interface{}) interface{} {
	switch t := v.(type) {
	case map[string]interface{}:
		out := make(map[string]interface{}, len(t))
		for k, val := range t {
			if isSensitive(k) {
				out[k] = "***"
			} else {
				out[k] = redact(val)
			}
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(t))
		for i, val := range t {
			out[i] = redact(val)
		}
		return out
	default:
		return v
	}
}

// redactJSON marshals a redacted view of v for display; falls back to raw.
func redactJSON(v interface{}, raw []byte) []byte {
	if v == nil {
		return raw
	}
	if b, err := json.Marshal(redact(v)); err == nil {
		return b
	}
	return raw
}

// --- HTTP Executor (with retry + logging) ---

var HTTPLog = true

func ExecuteHTTPRequest(req *http.Request) *HTTPResponse {
	if state.DryRun || state.ListMode {
		// Dry-run: no network. Return an empty stub for the request and proceed
		// so validators still run and *record* their assertions.
		fmt.Printf("    ▷ (dry-run) %s %s\n", req.Method, req.URL.String())
		return &HTTPResponse{StatusCode: 0, Body: map[string]interface{}{}}
	}

	client := getHTTPClient()
	maxRetry := GetConfig().Retry

	// Read request body for logging/retry
	var reqBodyBytes []byte
	var reqBody interface{}
	if req.Body != nil {
		reqBodyBytes, _ = io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewBuffer(reqBodyBytes))
		if len(reqBodyBytes) > 0 {
			json.Unmarshal(reqBodyBytes, &reqBody)
		}
	}

	if HTTPLog {
		fmt.Printf("    ▶ %s %s\n", req.Method, req.URL.String())
		if len(reqBodyBytes) > 0 {
			fmt.Printf("      Request: %s\n", redactJSON(reqBody, reqBodyBytes))
		}
	}

	var resp *http.Response
	var err error
	start := time.Now()

	// Retry loop
	for attempt := 0; attempt <= maxRetry; attempt++ {
		if attempt > 0 {
			// Reset body for retry
			req.Body = io.NopCloser(bytes.NewBuffer(reqBodyBytes))
			if HTTPLog {
				fmt.Printf("      ↻ Retry %d/%d\n", attempt, maxRetry)
			}
			time.Sleep(time.Duration(attempt) * time.Second)
		}

		resp, err = client.Do(req)
		if err == nil {
			break
		}
	}

	if err != nil {
		if HTTPLog {
			fmt.Printf("      ✗ Error: %v\n", err)
		}
		return &HTTPResponse{Error: err}
	}
	defer resp.Body.Close()

	rawBody, _ := io.ReadAll(resp.Body)
	duration := time.Since(start)

	var body map[string]interface{}
	json.Unmarshal(rawBody, &body)

	if HTTPLog {
		fmt.Printf("    ◀ %d (%s)\n", resp.StatusCode, duration.Round(time.Millisecond))
		display := redactJSON(body, rawBody)
		if len(display) > 0 && len(display) < 500 {
			fmt.Printf("      Response: %s\n", display)
		} else if len(display) >= 500 {
			fmt.Printf("      Response: %s...\n", display[:200])
		}
	}

	// Structured log for report — redacted at the boundary (§5.3).
	logEntry := StepLog{
		Step:     state.CurrentStep(),
		Method:   req.Method,
		URL:      req.URL.String(),
		Request:  redact(reqBody),
		Status:   resp.StatusCode,
		Response: redact(body),
		Duration: duration.Round(time.Millisecond).String(),
	}
	scenarioLogs = appendScenarioLog(logEntry)
	events.EmitEvent(events.EventHTTP, logEntry)

	return &HTTPResponse{
		StatusCode: resp.StatusCode,
		Body:       body,
		RawBody:    rawBody,
	}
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

// --- Validators (mode-agnostic; reporting is delegated to the Checker) ---
//
// Every validator builds a structured Check and defers the real Gomega
// check into a closure. The active Checker decides whether to run the check
// (real run) or just record it (dry run). No `if DryRun` appears here.

func ValidateStatusCode(response *HTTPResponse, expectedStatus int) {
	checks.Assert(
		checks.Assertion("status", "", expectedStatus, response.StatusCode,
			fmt.Sprintf("status is %d", expectedStatus)),
		func() {
			Expect(response.StatusCode).To(Equal(expectedStatus),
				fmt.Sprintf("Expected status %d, got %d", expectedStatus, response.StatusCode))
		},
	)
}

func ValidateResponseBody(response *HTTPResponse, field string) {
	checks.Assert(
		checks.Assertion("field", field, nil, response.Body,
			fmt.Sprintf("has field '%s'", field)),
		func() {
			Expect(response.Body).To(HaveKey(field),
				fmt.Sprintf("Response missing field: %s", field))
		},
	)
}

func ValidateErrorMessage(response *HTTPResponse, expectedMessage string) {
	checks.Assert(
		checks.Assertion("error", "", expectedMessage, errString(response.Error),
			fmt.Sprintf("error is '%s'", expectedMessage)),
		func() {
			Expect(response.Error).NotTo(BeNil(), "Expected error but got none")
			Expect(response.Error.Error()).To(Equal(expectedMessage))
		},
	)
}

func ValidateBodyField(response *HTTPResponse, field string, expectedValue interface{}) {
	checks.Assert(
		checks.Assertion("field", field, expectedValue, response.Body[field],
			fmt.Sprintf("field '%s' is %v", field, expectedValue)),
		func() {
			Expect(response.Body).To(HaveKey(field))
			Expect(response.Body[field]).To(Equal(expectedValue))
		},
	)
}

// --- JMESPath ---

func JMESPathQuery(data interface{}, query string) (interface{}, error) {
	return jmespath.Search(query, data)
}

func JMESPathQueryString(data interface{}, query string) (string, error) {
	result, err := jmespath.Search(query, data)
	if err != nil {
		return "", err
	}
	switch v := result.(type) {
	case string:
		return v, nil
	case nil:
		return "", fmt.Errorf("query returned nil")
	default:
		return fmt.Sprintf("%v", v), nil
	}
}

func JMESPathQueryInt(data interface{}, query string) (int, error) {
	result, err := jmespath.Search(query, data)
	if err != nil {
		return 0, err
	}
	switch v := result.(type) {
	case int:
		return v, nil
	case float64:
		return int(v), nil
	default:
		return 0, fmt.Errorf("cannot convert %T to int", result)
	}
}

// --- JMESPath Validators (mode-agnostic) ---

func ValidateJMESPathValue(data interface{}, query string, expectedValue interface{}) {
	result, _ := jmespath.Search(query, data)
	checks.Assert(
		checks.Assertion("jmespath", query, expectedValue, result,
			fmt.Sprintf("%s is %v", query, expectedValue)),
		func() {
			res, err := jmespath.Search(query, data)
			Expect(err).NotTo(HaveOccurred(), "JMESPath query failed")
			Expect(res).To(Equal(expectedValue), fmt.Sprintf("JMESPath '%s'", query))
		},
	)
}

func ValidateJMESPathExists(data interface{}, query string) {
	result, _ := jmespath.Search(query, data)
	checks.Assert(
		checks.Assertion("jmespath", query, nil, result,
			fmt.Sprintf("%s exists", query)),
		func() {
			res, err := jmespath.Search(query, data)
			Expect(err).NotTo(HaveOccurred())
			Expect(res).NotTo(BeNil(), fmt.Sprintf("JMESPath '%s' returned nil", query))
		},
	)
}

// ValidateJMESPathNotEmpty asserts a JMESPath value is present and non-empty.
func ValidateJMESPathNotEmpty(data interface{}, query string) {
	result, _ := jmespath.Search(query, data)
	checks.Assert(
		checks.Assertion("not-empty", query, "not empty", result,
			fmt.Sprintf("%s is not empty", query)),
		func() {
			res, err := jmespath.Search(query, data)
			Expect(err).NotTo(HaveOccurred(), "JMESPath query failed")
			Expect(res).NotTo(BeNil(), fmt.Sprintf("JMESPath '%s' returned nil", query))
			Expect(fmt.Sprintf("%v", res)).NotTo(BeEmpty(), fmt.Sprintf("JMESPath '%s' should not be empty", query))
		},
	)
}

// ValidateJMESPathGreaterThan asserts a numeric JMESPath value exceeds a bound.
func ValidateJMESPathGreaterThan(data interface{}, query string, bound float64) {
	result, _ := jmespath.Search(query, data)
	checks.Assert(
		checks.Assertion("gt", query, bound, result,
			fmt.Sprintf("%s > %v", query, bound)),
		func() {
			res, err := jmespath.Search(query, data)
			Expect(err).NotTo(HaveOccurred(), "JMESPath query failed")
			Expect(toFloat(res)).To(BeNumerically(">", bound), fmt.Sprintf("JMESPath '%s' should be > %v", query, bound))
		},
	)
}

func toFloat(v interface{}) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	default:
		return 0
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
