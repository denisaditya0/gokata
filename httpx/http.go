// Package httpx wraps net/http with the framework's policy: client, retry,
// structured logging (redacted per §5.3), and the mode-agnostic validators
// that route through the checks seam.
package httpx

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"

	"github.com/denisaditya0/gokata/checks"
	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/httpx/response"
	"github.com/jmespath/go-jmespath"
	. "github.com/onsi/gomega"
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
// path prefix in the base; absolute targets pass through unchanged.
func resolveURL(base, target string) (string, error) {
	ref, err := url.Parse(target)
	if err != nil {
		return "", fmt.Errorf("parse url %q: %w", target, err)
	}
	if ref.IsAbs() {
		return target, nil
	}
	return base + target, nil
}

// --- Redaction (§5.3) ---
//
// Values under credential-shaped keys are masked in console output and stored
// logs alike. Validators always see the real values — redaction happens only
// at the logging/emit boundary (the event stream masks at its own boundary).

// redactJSON marshals a redacted view of v for display. Non-JSON bodies are
// still passed through text redaction before reaching the console.
func redactJSON(v interface{}, raw []byte) []byte {
	if v != nil {
		if b, err := json.Marshal(events.Redact(v)); err == nil {
			return b
		}
	}
	return []byte(events.RedactText(string(raw)))
}

// --- HTTP Executor ---

// readBody reads up to max bytes from r and reports whether the body was
// longer than the cap.
func readBody(r io.Reader, max int64) ([]byte, bool, error) {
	data, err := io.ReadAll(io.LimitReader(r, max+1))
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

// --- Validators (mode-agnostic; reporting is delegated to the Checker) ---
//
// Every validator builds a structured Check and defers the real Gomega
// check into a closure. The active Checker decides whether to run the check
// (real run) or just record it (dry run). No `if DryRun` appears here.

func ValidateStatusCode(resp *response.Response, expectedStatus int) {
	checks.Assert(
		checks.Assertion("status", "", expectedStatus, resp.StatusCode,
			fmt.Sprintf("status is %d", expectedStatus)),
		func() {
			Expect(resp.StatusCode).To(Equal(expectedStatus),
				fmt.Sprintf("Expected status %d, got %d", expectedStatus, resp.StatusCode))
		},
	)
}

func ValidateResponseBody(resp *response.Response, field string) {
	checks.Assert(
		checks.Assertion("field", field, nil, resp.Body,
			fmt.Sprintf("has field '%s'", field)),
		func() {
			Expect(bodyFields(resp)).To(HaveKey(field),
				fmt.Sprintf("Response missing field: %s", field))
		},
	)
}

func ValidateErrorMessage(resp *response.Response, expectedMessage string) {
	checks.Assert(
		checks.Assertion("error", "", expectedMessage, errString(resp.Error),
			fmt.Sprintf("error is '%s'", expectedMessage)),
		func() {
			Expect(resp.Error).NotTo(BeNil(), "Expected error but got none")
			Expect(resp.Error.Error()).To(Equal(expectedMessage))
		},
	)
}

func ValidateBodyField(resp *response.Response, field string, expectedValue interface{}) {
	fields := bodyFields(resp)
	checks.Assert(
		checks.Assertion("field", field, expectedValue, fields[field],
			fmt.Sprintf("field '%s' is %v", field, expectedValue)),
		func() {
			Expect(fields).To(HaveKey(field))
			Expect(fields[field]).To(Equal(expectedValue))
		},
	)
}

// bodyFields returns a JSON-object Body as a map; other bodies yield nil.
func bodyFields(resp *response.Response) map[string]interface{} {
	fields, _ := resp.Body.(map[string]interface{})
	return fields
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
		checks.Assertion("not-empty", query, nil, result,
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
