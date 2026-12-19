package validate

import (
	"errors"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/denisaditya0/gokata/checks"
	"github.com/denisaditya0/gokata/httpx/response"
	"github.com/onsi/gomega"
)

// TestMain installs a panicking Gomega fail handler so assertion failures can
// be observed without a testing.T (which would Goexit and defeat recovery).
func TestMain(m *testing.M) {
	gomega.RegisterFailHandler(func(message string, callerSkip ...int) {
		panic(assertFailure{message})
	})
	os.Exit(m.Run())
}

type assertFailure struct{ message string }

// recorder captures the structured Check and runs the deferred assertion, so
// tests exercise the metadata and the Gomega path together.
type recorder struct{ checks []checks.Check }

func (r *recorder) Check(c checks.Check, assert checks.AssertFn) {
	c.Passed = true
	r.checks = append(r.checks, c)
	if assert != nil {
		assert()
	}
}

func record(t *testing.T) *recorder {
	t.Helper()
	r := &recorder{}
	checks.SetChecker(r)
	t.Cleanup(func() { checks.SetChecker(&checks.RealChecker{}) })
	return r
}

func lastCheck(t *testing.T, r *recorder) checks.Check {
	t.Helper()
	if len(r.checks) == 0 {
		t.Fatal("no check recorded")
	}
	return r.checks[len(r.checks)-1]
}

func mustFail(t *testing.T, fn func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Fatal("expected the assertion to fail")
		}
	}()
	fn()
}

func sample() *response.Response {
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	h.Set("X-Request-Id", "req-1")
	body := []byte(`{"id":7,"title":"Item","items":[1,2,3],"total":3}`)
	return response.New(http.StatusOK, h, body, 150*time.Millisecond, false)
}

func TestStatusCode(t *testing.T) {
	r := record(t)
	StatusCode(sample(), 200)
	c := lastCheck(t, r)
	if c.Kind != "status" || c.Expected != 200 || c.Actual != 200 {
		t.Errorf("check = %+v", c)
	}
	mustFail(t, func() { StatusCode(sample(), 201) })
}

func TestHeader(t *testing.T) {
	r := record(t)
	Header(sample(), "X-Request-Id", "req-1")
	c := lastCheck(t, r)
	if c.Kind != "header" || c.Path != "X-Request-Id" || c.Expected != "req-1" || c.Actual != "req-1" {
		t.Errorf("check = %+v", c)
	}
	mustFail(t, func() { Header(sample(), "X-Request-Id", "req-2") })
}

func TestContains(t *testing.T) {
	r := record(t)
	Contains(sample(), "Item")
	c := lastCheck(t, r)
	if c.Kind != "contains" || c.Expected != "Item" {
		t.Errorf("check = %+v", c)
	}
	mustFail(t, func() { Contains(sample(), "Missing") })
}

func TestRegex(t *testing.T) {
	r := record(t)
	Regex(sample(), `"title":"\w+"`)
	c := lastCheck(t, r)
	if c.Kind != "regex" || c.Expected != `"title":"\w+"` {
		t.Errorf("check = %+v", c)
	}
	mustFail(t, func() { Regex(sample(), `"missing":\w+`) })
	mustFail(t, func() { Regex(sample(), "[") })
}

func TestHasFieldAndBodyField(t *testing.T) {
	r := record(t)
	HasField(sample(), "id")
	c := lastCheck(t, r)
	if c.Kind != "field" || c.Path != "id" || c.Actual != float64(7) {
		t.Errorf("has-field check = %+v", c)
	}
	mustFail(t, func() { HasField(sample(), "missing") })

	BodyField(sample(), "title", "Item")
	c = lastCheck(t, r)
	if c.Kind != "field" || c.Path != "title" || c.Expected != "Item" || c.Actual != "Item" {
		t.Errorf("body-field check = %+v", c)
	}
	mustFail(t, func() { BodyField(sample(), "title", "Other") })
}

func TestErrorMessage(t *testing.T) {
	r := record(t)
	resp := &response.Response{Error: errors.New("boom")}
	ErrorMessage(resp, "boom")
	c := lastCheck(t, r)
	if c.Kind != "error" || c.Expected != "boom" || c.Actual != "boom" {
		t.Errorf("check = %+v", c)
	}
	mustFail(t, func() { ErrorMessage(&response.Response{}, "boom") })
}

func TestJMESPathValidators(t *testing.T) {
	r := record(t)
	data := sample().Body

	JMESPathValue(data, "title", "Item")
	if c := lastCheck(t, r); c.Kind != "jmespath" || c.Path != "title" || c.Expected != "Item" {
		t.Errorf("value check = %+v", c)
	}
	mustFail(t, func() { JMESPathValue(data, "title", "Other") })

	JMESPathExists(data, "items")
	if c := lastCheck(t, r); c.Kind != "jmespath" || c.Path != "items" {
		t.Errorf("exists check = %+v", c)
	}
	mustFail(t, func() { JMESPathExists(data, "missing") })

	JMESPathNotEmpty(data, "items")
	if c := lastCheck(t, r); c.Kind != "not-empty" || c.Path != "items" {
		t.Errorf("not-empty check = %+v", c)
	}
	mustFail(t, func() { JMESPathNotEmpty(data, "missing") })

	JMESPathGreaterThan(data, "total", 0)
	if c := lastCheck(t, r); c.Kind != "gt" || c.Path != "total" || c.Expected != float64(0) {
		t.Errorf("gt check = %+v", c)
	}
	mustFail(t, func() { JMESPathGreaterThan(data, "total", 10) })
}

func TestLength(t *testing.T) {
	r := record(t)
	Length(sample().Body, "items", 3)
	c := lastCheck(t, r)
	if c.Kind != "length" || c.Path != "items" || c.Expected != 3 || c.Actual != 3 {
		t.Errorf("check = %+v", c)
	}
	mustFail(t, func() { Length(sample().Body, "items", 2) })
	mustFail(t, func() { Length(sample().Body, "title", 99) })
}

func TestLatency(t *testing.T) {
	r := record(t)
	Latency(sample(), 200*time.Millisecond)
	c := lastCheck(t, r)
	if c.Kind != "latency" || c.Expected != "200ms" || c.Actual != "150ms" {
		t.Errorf("check = %+v", c)
	}
	mustFail(t, func() { Latency(sample(), 100*time.Millisecond) })
	mustFail(t, func() { Latency(nil, time.Second) })
	mustFail(t, func() { Latency(&response.Response{Error: errors.New("boom")}, time.Second) })
}

func TestSchema(t *testing.T) {
	schema := map[string]interface{}{
		"type":     "object",
		"required": []interface{}{"id", "title"},
		"properties": map[string]interface{}{
			"id":    map[string]interface{}{"type": "integer"},
			"title": map[string]interface{}{"type": "string"},
		},
	}
	r := record(t)
	Schema(sample(), schema)
	if c := lastCheck(t, r); c.Kind != "schema" {
		t.Errorf("check = %+v", c)
	}
	mustFail(t, func() { Schema(sample(), map[string]interface{}{"required": []interface{}{"missing"}}) })
	mustFail(t, func() { Schema(sample(), map[string]interface{}{"type": 42}) })
}

func TestSchemaRejectsInvalidResponsesAndContentType(t *testing.T) {
	schema := map[string]interface{}{
		"type":       "object",
		"required":   []interface{}{"id"},
		"properties": map[string]interface{}{"id": map[string]interface{}{"type": "integer"}},
	}
	record(t)

	mustFail(t, func() { Schema(nil, schema) })
	mustFail(t, func() {
		Schema(&response.Response{Error: errors.New("transport"), Header: jsonHeader("application/json")}, schema)
	})
	mustFail(t, func() {
		Schema(&response.Response{
			StatusCode: http.StatusOK, Header: jsonHeader("application/json"),
			RawBody: []byte(`{"id":1}`), Truncated: true,
		}, schema)
	})
	mustFail(t, func() { Schema(response.New(200, nil, []byte(`{"id":1}`), 0, false), schema) })
	mustFail(t, func() {
		Schema(response.New(200, jsonHeader("text/html"), []byte(`{"id":1}`), 0, false), schema)
	})
	mustFail(t, func() {
		Schema(response.New(200, jsonHeader("application/json"), []byte(`{"id":`), 0, false), schema)
	})
	mustFail(t, func() {
		Schema(response.New(200, jsonHeader("application/json"), []byte(`{"id":1}{"id":2}`), 0, false), schema)
	})
	mustFail(t, func() {
		Schema(response.New(200, jsonHeader("application/problem+json"), []byte(`{"id":"wrong"}`), 0, false), schema)
	})
	Schema(response.New(200, jsonHeader("application/problem+json"), []byte(`{"id":1}`), 0, false), schema)
}

func TestSchemaPreservesNumberPrecision(t *testing.T) {
	const large = int64(9007199254740993)
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"n": map[string]interface{}{"type": "integer", "minimum": large},
		},
		"required": []interface{}{"n"},
	}
	record(t)
	Schema(response.New(200, jsonHeader("application/json"), []byte(`{"n":9007199254740993}`), 0, false), schema)
	mustFail(t, func() {
		Schema(response.New(200, jsonHeader("application/json"), []byte(`{"n":9007199254740992}`), 0, false), schema)
	})
}

func TestSchemaRejectsAdditionalProperties(t *testing.T) {
	schema := map[string]interface{}{
		"type":                 "object",
		"properties":           map[string]interface{}{"id": map[string]interface{}{"type": "integer"}},
		"required":             []interface{}{"id"},
		"additionalProperties": false,
	}
	record(t)
	Schema(response.New(200, jsonHeader("application/json"), []byte(`{"id":1}`), 0, false), schema)
	mustFail(t, func() {
		Schema(response.New(200, jsonHeader("application/json"), []byte(`{"id":1,"extra":true}`), 0, false), schema)
	})
}

func TestSchemaEnforcesFormats(t *testing.T) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"email": map[string]interface{}{"type": "string", "format": "email"},
			"id":    map[string]interface{}{"type": "string", "format": "uuid"},
		},
		"required": []interface{}{"email", "id"},
	}
	record(t)
	Schema(response.New(200, jsonHeader("application/json"),
		[]byte(`{"email":"user@example.com","id":"123e4567-e89b-12d3-a456-426614174000"}`), 0, false), schema)
	mustFail(t, func() {
		Schema(response.New(200, jsonHeader("application/json"),
			[]byte(`{"email":"not-an-email","id":"123e4567-e89b-12d3-a456-426614174000"}`), 0, false), schema)
	})
	mustFail(t, func() {
		Schema(response.New(200, jsonHeader("application/json"),
			[]byte(`{"email":"user@example.com","id":"not-a-uuid"}`), 0, false), schema)
	})
}

func TestCompileSchemaCachesByContent(t *testing.T) {
	first, err := compileSchema(map[string]interface{}{
		"type": "object", "properties": map[string]interface{}{"a": map[string]interface{}{"type": "string"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := compileSchema(map[string]interface{}{
		"properties": map[string]interface{}{"a": map[string]interface{}{"type": "string"}}, "type": "object",
	})
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Error("compiled schema was not reused for equal content")
	}
	if _, err := compileSchema(map[string]interface{}{"type": 42}); err == nil {
		t.Fatal("invalid schema compiled")
	}
	if _, err := compileSchema(map[string]interface{}{"type": 42}); err == nil {
		t.Fatal("invalid schema compiled on second call")
	}
}

func jsonHeader(contentType string) http.Header {
	return http.Header{"Content-Type": {contentType}}
}

func TestEventuallyConverges(t *testing.T) {
	r := record(t)
	attempts := 0
	fetch := func() *response.Response {
		attempts++
		return &response.Response{StatusCode: http.StatusOK}
	}
	check := func(*response.Response) error {
		if attempts < 3 {
			return errors.New("not yet")
		}
		return nil
	}
	eventually(fetch, time.Second, time.Millisecond, check, false)
	if attempts != 3 {
		t.Errorf("attempts = %d, want 3", attempts)
	}
	if c := lastCheck(t, r); c.Kind != "eventually" {
		t.Errorf("check = %+v", c)
	}
}

func TestEventuallyTimesOut(t *testing.T) {
	record(t)
	mustFail(t, func() {
		eventually(func() *response.Response { return &response.Response{} },
			5*time.Millisecond, time.Millisecond,
			func(*response.Response) error { return errors.New("never") }, false)
	})
}

func TestEventuallyRecordsOnceWithoutWaiting(t *testing.T) {
	r := record(t)
	fetches, checks := 0, 0
	eventually(
		func() *response.Response { fetches++; return &response.Response{} },
		time.Hour, time.Hour,
		func(*response.Response) error { checks++; return errors.New("never") },
		true,
	)
	if fetches != 1 || checks != 0 {
		t.Errorf("fetches=%d checks=%d, want 1 and 0", fetches, checks)
	}
	if c := lastCheck(t, r); c.Kind != "eventually" || !c.Passed {
		t.Errorf("check = %+v", c)
	}
}

func TestJMESPathNotEmptyRejectsEmptyContainers(t *testing.T) {
	data := map[string]interface{}{
		"emptyString": "",
		"emptyList":   []interface{}{},
		"emptyMap":    map[string]interface{}{},
		"zero":        0,
		"false":       false,
		"items":       []interface{}{1},
	}
	record(t)
	mustFail(t, func() { JMESPathNotEmpty(data, "emptyString") })
	mustFail(t, func() { JMESPathNotEmpty(data, "emptyList") })
	mustFail(t, func() { JMESPathNotEmpty(data, "emptyMap") })
	mustFail(t, func() { JMESPathNotEmpty(data, "missing") })
	JMESPathNotEmpty(data, "zero")
	JMESPathNotEmpty(data, "false")
	JMESPathNotEmpty(data, "items")
}

func TestJMESPathGreaterThanRequiresNumber(t *testing.T) {
	data := map[string]interface{}{
		"title": "Item",
		"flag":  true,
		"total": 3,
		"uint":  uint8(2),
	}
	record(t)
	mustFail(t, func() { JMESPathGreaterThan(data, "title", -1) })
	mustFail(t, func() { JMESPathGreaterThan(data, "flag", -1) })
	mustFail(t, func() { JMESPathGreaterThan(data, "missing", -1) })
	mustFail(t, func() { JMESPathGreaterThan(data, "total", 3) })
	JMESPathGreaterThan(data, "total", 2)
	JMESPathGreaterThan(data, "uint", 1)
}

func TestLengthRejectsUnsupportedTypes(t *testing.T) {
	data := map[string]interface{}{
		"items":  []interface{}{1, 2, 3},
		"title":  "Item",
		"total":  3,
		"empty":  []interface{}{},
		"mapped": map[string]interface{}{"a": 1},
	}
	record(t)
	mustFail(t, func() { Length(data, "missing", 0) })
	mustFail(t, func() { Length(data, "total", 0) })
	mustFail(t, func() { Length(data, "title", 99) })
	Length(data, "items", 3)
	Length(data, "title", 4)
	Length(data, "empty", 0)
	Length(data, "mapped", 1)
}

func TestEventuallyLongIntervalStopsAtDeadline(t *testing.T) {
	record(t)
	start := time.Now()
	mustFail(t, func() {
		eventually(
			func() *response.Response { return &response.Response{} },
			20*time.Millisecond, time.Hour,
			func(*response.Response) error { return errors.New("never") },
			false,
		)
	})
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("Eventually with long interval slept %s past its deadline", elapsed)
	}
}

func TestEventuallyRequiresFunctions(t *testing.T) {
	record(t)
	mustFail(t, func() { eventually(nil, time.Second, 0, nil, false) })
}

func TestNilResponseIsSafe(t *testing.T) {
	r := record(t)
	mustFail(t, func() { StatusCode(nil, 200) })
	if c := lastCheck(t, r); c.Actual != 0 {
		t.Errorf("check = %+v", c)
	}
}

func TestResponseValidatorsRejectNilAndError(t *testing.T) {
	record(t)
	errResp := &response.Response{Error: errors.New("transport failed")}
	cases := []struct {
		name string
		fn   func()
	}{
		{"status nil", func() { StatusCode(nil, 0) }},
		{"status error", func() { StatusCode(errResp, 0) }},
		{"header nil", func() { Header(nil, "X-Test", "") }},
		{"header error", func() { Header(errResp, "X-Test", "") }},
		{"contains nil", func() { Contains(nil, "") }},
		{"contains error", func() { Contains(errResp, "") }},
		{"regex nil", func() { Regex(nil, "") }},
		{"regex error", func() { Regex(errResp, "") }},
		{"field nil", func() { HasField(nil, "id") }},
		{"field error", func() { HasField(errResp, "id") }},
		{"body field nil", func() { BodyField(nil, "id", nil) }},
		{"body field error", func() { BodyField(errResp, "id", nil) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mustFail(t, tc.fn)
		})
	}
}

func TestSnippetCapsLongBodies(t *testing.T) {
	long := make([]byte, maxSnippetBytes+10)
	for i := range long {
		long[i] = 'a'
	}
	got := snippet(string(long))
	if len(got) != maxSnippetBytes+3 || got[len(got)-3:] != "..." {
		t.Errorf("snippet length = %d", len(got))
	}
}
