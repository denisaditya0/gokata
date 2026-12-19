package validate

import (
	"fmt"
	"reflect"
	"regexp"
	"time"

	"github.com/denisaditya0/gokata/checks"
	"github.com/denisaditya0/gokata/httpx/response"
	"github.com/denisaditya0/gokata/state"
	"github.com/jmespath/go-jmespath"
	"github.com/onsi/gomega"
)

const maxSnippetBytes = 200

// emptyIfNil treats a nil response as an empty one so a failed request fails
// the check instead of panicking.
func emptyIfNil(resp *response.Response) *response.Response {
	if resp == nil {
		return &response.Response{}
	}
	return resp
}

// requireResponse rejects nil responses and transport errors before a
// response-based assertion inspects status, headers or body.
func requireResponse(resp *response.Response, nilResp bool, what string) {
	gomega.Expect(nilResp).To(gomega.BeFalse(), what+" requires a response")
	gomega.Expect(resp.Error == nil).To(gomega.BeTrue(), what+" requires a successful response")
}

// StatusCode asserts resp.StatusCode equals want.
func StatusCode(resp *response.Response, want int) {
	nilResp := resp == nil
	resp = emptyIfNil(resp)
	checks.Assert(
		checks.Assertion("status", "", want, resp.StatusCode,
			fmt.Sprintf("status is %d", want)),
		func() {
			requireResponse(resp, nilResp, "status")
			gomega.Expect(resp.StatusCode).To(gomega.Equal(want),
				fmt.Sprintf("Expected status %d, got %d", want, resp.StatusCode))
		},
	)
}

// Header asserts the named response header equals want.
func Header(resp *response.Response, name, want string) {
	nilResp := resp == nil
	resp = emptyIfNil(resp)
	got := resp.Header.Get(name)
	checks.Assert(
		checks.Assertion("header", name, want, got,
			fmt.Sprintf("header %s is %q", name, want)),
		func() {
			requireResponse(resp, nilResp, "header")
			gomega.Expect(got).To(gomega.Equal(want), fmt.Sprintf("header %s", name))
		},
	)
}

// Contains asserts the raw body contains want.
func Contains(resp *response.Response, want string) {
	nilResp := resp == nil
	resp = emptyIfNil(resp)
	body := string(resp.RawBody)
	checks.Assert(
		checks.Assertion("contains", "", want, snippet(body),
			fmt.Sprintf("body contains %q", want)),
		func() {
			requireResponse(resp, nilResp, "contains")
			gomega.Expect(body).To(gomega.ContainSubstring(want),
				fmt.Sprintf("body should contain %q", want))
		},
	)
}

// Regex asserts the raw body matches pattern.
func Regex(resp *response.Response, pattern string) {
	nilResp := resp == nil
	resp = emptyIfNil(resp)
	body := string(resp.RawBody)
	re, err := regexp.Compile(pattern)
	checks.Assert(
		checks.Assertion("regex", "", pattern, snippet(body),
			fmt.Sprintf("body matches %q", pattern)),
		func() {
			requireResponse(resp, nilResp, "regex")
			gomega.Expect(err).NotTo(gomega.HaveOccurred(),
				fmt.Sprintf("invalid regex %q", pattern))
			gomega.Expect(re.MatchString(body)).To(gomega.BeTrue(),
				fmt.Sprintf("body should match %q", pattern))
		},
	)
}

// HasField asserts the JSON-object body contains field.
func HasField(resp *response.Response, field string) {
	nilResp := resp == nil
	resp = emptyIfNil(resp)
	fields := bodyFields(resp)
	checks.Assert(
		checks.Assertion("field", field, nil, fields[field],
			fmt.Sprintf("has field '%s'", field)),
		func() {
			requireResponse(resp, nilResp, "field")
			gomega.Expect(fields).To(gomega.HaveKey(field),
				fmt.Sprintf("Response missing field: %s", field))
		},
	)
}

// BodyField asserts the JSON-object body field equals want.
func BodyField(resp *response.Response, field string, want interface{}) {
	nilResp := resp == nil
	resp = emptyIfNil(resp)
	fields := bodyFields(resp)
	checks.Assert(
		checks.Assertion("field", field, want, fields[field],
			fmt.Sprintf("field '%s' is %v", field, want)),
		func() {
			requireResponse(resp, nilResp, "field")
			gomega.Expect(fields).To(gomega.HaveKey(field))
			gomega.Expect(fields[field]).To(gomega.Equal(want))
		},
	)
}

// ErrorMessage asserts resp.Error is set and its message equals want.
func ErrorMessage(resp *response.Response, want string) {
	resp = emptyIfNil(resp)
	got := ""
	if resp.Error != nil {
		got = resp.Error.Error()
	}
	checks.Assert(
		checks.Assertion("error", "", want, got,
			fmt.Sprintf("error is '%s'", want)),
		func() {
			gomega.Expect(resp.Error).NotTo(gomega.BeNil(), "Expected error but got none")
			gomega.Expect(resp.Error.Error()).To(gomega.Equal(want))
		},
	)
}

// JMESPathValue asserts the query result over data equals want.
func JMESPathValue(data interface{}, query string, want interface{}) {
	result, searchErr := jmespath.Search(query, data)
	checks.Assert(
		checks.Assertion("jmespath", query, want, result,
			fmt.Sprintf("%s is %v", query, want)),
		func() {
			gomega.Expect(searchErr).NotTo(gomega.HaveOccurred(), "JMESPath query failed")
			gomega.Expect(result).To(gomega.Equal(want), fmt.Sprintf("JMESPath '%s'", query))
		},
	)
}

// JMESPathExists asserts the query returns a non-nil value.
func JMESPathExists(data interface{}, query string) {
	result, searchErr := jmespath.Search(query, data)
	checks.Assert(
		checks.Assertion("jmespath", query, nil, result,
			fmt.Sprintf("%s exists", query)),
		func() {
			gomega.Expect(searchErr).NotTo(gomega.HaveOccurred(), "JMESPath query failed")
			gomega.Expect(result).NotTo(gomega.BeNil(), fmt.Sprintf("JMESPath '%s' returned nil", query))
		},
	)
}

// JMESPathNotEmpty asserts the query returns a present, non-empty value.
func JMESPathNotEmpty(data interface{}, query string) {
	result, searchErr := jmespath.Search(query, data)
	checks.Assert(
		checks.Assertion("not-empty", query, nil, result,
			fmt.Sprintf("%s is not empty", query)),
		func() {
			gomega.Expect(searchErr).NotTo(gomega.HaveOccurred(), "JMESPath query failed")
			gomega.Expect(result).NotTo(gomega.BeNil(), fmt.Sprintf("JMESPath '%s' returned nil", query))
			gomega.Expect(nonEmpty(result)).To(gomega.BeTrue(),
				fmt.Sprintf("JMESPath '%s' should not be empty", query))
		},
	)
}

// JMESPathGreaterThan asserts a numeric query result exceeds bound.
func JMESPathGreaterThan(data interface{}, query string, bound float64) {
	result, searchErr := jmespath.Search(query, data)
	checks.Assert(
		checks.Assertion("gt", query, bound, result,
			fmt.Sprintf("%s > %v", query, bound)),
		func() {
			gomega.Expect(searchErr).NotTo(gomega.HaveOccurred(), "JMESPath query failed")
			num, numeric := toFloat(result)
			gomega.Expect(numeric).To(gomega.BeTrue(),
				fmt.Sprintf("JMESPath '%s' should be numeric", query))
			gomega.Expect(num).To(gomega.BeNumerically(">", bound),
				fmt.Sprintf("JMESPath '%s' should be > %v", query, bound))
		},
	)
}

// Length asserts the query result (string, array or map) has length want.
func Length(data interface{}, query string, want int) {
	result, searchErr := jmespath.Search(query, data)
	length, lengthOK := lengthOf(result)
	var actual interface{}
	if lengthOK {
		actual = length
	}
	checks.Assert(
		checks.Assertion("length", query, want, actual,
			fmt.Sprintf("length of %s is %d", query, want)),
		func() {
			gomega.Expect(searchErr).NotTo(gomega.HaveOccurred(), "JMESPath query failed")
			gomega.Expect(lengthOK).To(gomega.BeTrue(),
				fmt.Sprintf("JMESPath '%s' should be a string, array or map", query))
			gomega.Expect(length).To(gomega.Equal(want),
				fmt.Sprintf("length of JMESPath '%s'", query))
		},
	)
}

// Latency asserts the response completed within max.
func Latency(resp *response.Response, max time.Duration) {
	nilResp := resp == nil
	resp = emptyIfNil(resp)
	got := resp.Duration
	checks.Assert(
		checks.Assertion("latency", "", max.String(), got.String(),
			fmt.Sprintf("latency within %s", max)),
		func() {
			requireResponse(resp, nilResp, "latency")
			gomega.Expect(got).To(gomega.BeNumerically("<=", max),
				fmt.Sprintf("latency %s exceeds %s", got, max))
		},
	)
}

// Eventually polls fetch until check returns nil or timeout expires; the last
// error is the failure. interval <= 0 retries without sleeping. In a scan or
// dry run it fetches once and records the check without waiting.
func Eventually(fetch func() *response.Response, timeout, interval time.Duration, check func(*response.Response) error) {
	eventually(fetch, timeout, interval, check, state.Recording())
}

func eventually(fetch func() *response.Response, timeout, interval time.Duration, check func(*response.Response) error, recording bool) {
	desc := fmt.Sprintf("converges within %s", timeout)
	if recording {
		if fetch != nil {
			fetch()
		}
		checks.Assert(checks.Assertion("eventually", "", nil, nil, desc), func() {})
		return
	}
	if fetch == nil || check == nil {
		checks.Assert(checks.Assertion("eventually", "", nil, nil, desc), func() {
			gomega.Expect(fetch).NotTo(gomega.BeNil(), "Eventually requires a fetch function")
			gomega.Expect(check).NotTo(gomega.BeNil(), "Eventually requires a check function")
		})
		return
	}
	checks.Assert(checks.Assertion("eventually", "", nil, nil, desc), func() {
		deadline := time.Now().Add(timeout)
		var last error
		for {
			last = check(fetch())
			if last == nil {
				return
			}
			remaining := time.Until(deadline)
			if remaining <= 0 {
				break
			}
			wait := interval
			if wait > remaining {
				wait = remaining
			}
			if wait > 0 {
				time.Sleep(wait)
			}
			if !time.Now().Before(deadline) {
				break
			}
		}
		gomega.Expect(last).NotTo(gomega.HaveOccurred(),
			fmt.Sprintf("Eventually did not converge within %s", timeout))
	})
}

// bodyFields returns a JSON-object Body as a map; other bodies yield nil.
func bodyFields(resp *response.Response) map[string]interface{} {
	fields, _ := resp.Body.(map[string]interface{})
	return fields
}

func nonEmpty(v interface{}) bool {
	if v == nil {
		return false
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.String, reflect.Slice, reflect.Array, reflect.Map:
		return rv.Len() > 0
	case reflect.Ptr, reflect.Interface:
		return !rv.IsNil()
	default:
		return true
	}
}

func lengthOf(v interface{}) (int, bool) {
	if v == nil {
		return 0, false
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.String, reflect.Slice, reflect.Array, reflect.Map:
		return rv.Len(), true
	default:
		return 0, false
	}
}

func toFloat(v interface{}) (float64, bool) {
	if v == nil {
		return 0, false
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Float32, reflect.Float64:
		return rv.Float(), true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(rv.Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return float64(rv.Uint()), true
	default:
		return 0, false
	}
}

func snippet(s string) string {
	if len(s) <= maxSnippetBytes {
		return s
	}
	return s[:maxSnippetBytes] + "..."
}
