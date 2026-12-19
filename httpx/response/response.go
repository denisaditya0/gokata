package response

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/jmespath/go-jmespath"
)

// MaxBodyBytes is the default cap on response body reads. Clients can override
// it through max_body_bytes or Client.MaxBodyBytes.
const MaxBodyBytes = 10 << 20

// Response is the result of one HTTP exchange. Body is the JSON-decoded value
// when RawBody parses as JSON, otherwise nil.
type Response struct {
	StatusCode int
	Header     http.Header
	Body       any
	RawBody    []byte
	Duration   time.Duration
	Truncated  bool
	Error      error
}

// New builds a Response and decodes rawBody as JSON into Body when it parses.
func New(statusCode int, header http.Header, rawBody []byte, duration time.Duration, truncated bool) *Response {
	r := &Response{
		StatusCode: statusCode,
		Header:     header,
		RawBody:    rawBody,
		Duration:   duration,
		Truncated:  truncated,
	}
	if len(rawBody) > 0 {
		var body any
		if json.Unmarshal(rawBody, &body) == nil {
			r.Body = body
		}
	}
	return r
}

// Decode unmarshals RawBody into v.
func (r *Response) Decode(v any) error {
	if len(r.RawBody) == 0 {
		return fmt.Errorf("response: body is empty")
	}
	if err := json.Unmarshal(r.RawBody, v); err != nil {
		return fmt.Errorf("response: decode body: %w", err)
	}
	return nil
}

// Query evaluates a JMESPath expression against Body.
func (r *Response) Query(expr string) (any, error) {
	result, err := jmespath.Search(expr, r.Body)
	if err != nil {
		return nil, fmt.Errorf("response: query %q: %w", expr, err)
	}
	return result, nil
}

// QueryString evaluates expr and returns the result as a string.
func (r *Response) QueryString(expr string) (string, error) {
	result, err := r.Query(expr)
	if err != nil {
		return "", err
	}
	switch v := result.(type) {
	case string:
		return v, nil
	case nil:
		return "", fmt.Errorf("response: query %q returned nil", expr)
	default:
		return fmt.Sprintf("%v", v), nil
	}
}

// QueryInt evaluates expr and converts a numeric result to int.
func (r *Response) QueryInt(expr string) (int, error) {
	result, err := r.Query(expr)
	if err != nil {
		return 0, err
	}
	switch v := result.(type) {
	case int:
		return v, nil
	case float64:
		return int(v), nil
	default:
		return 0, fmt.Errorf("response: query %q: cannot convert %T to int", expr, result)
	}
}
