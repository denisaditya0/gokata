package validate

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"strings"
	"sync"

	"github.com/denisaditya0/gokata/checks"
	"github.com/denisaditya0/gokata/httpx/response"
	"github.com/onsi/gomega"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

const schemaURL = "mem://response-schema.json"

type schemaResult struct {
	schema *jsonschema.Schema
	err    error
}

// schemaCache keys compiled schemas by the canonical JSON encoding of the
// schema value. Compiled schemas are immutable and safe to reuse.
var schemaCache sync.Map // map[[32]byte]schemaResult

// Schema asserts the raw response body is valid JSON and validates against
// schema, a JSON Schema value as decoded from JSON or YAML (typically
// map[string]any or []any). It uses the raw bytes so numbers keep their exact
// JSON representation and trailing documents are rejected.
func Schema(resp *response.Response, schema interface{}) {
	nilResp := resp == nil
	if resp == nil {
		resp = &response.Response{}
	}
	compiled, compileErr := compileSchema(schema)
	checks.Assert(
		checks.Assertion("schema", "", nil, nil, "body matches JSON schema"),
		func() {
			requireResponse(resp, nilResp, "schema")
			gomega.Expect(resp.Truncated).To(gomega.BeFalse(), "response body was truncated before schema validation")
			gomega.Expect(jsonContentType(resp.Header)).To(gomega.BeTrue(),
				fmt.Sprintf("schema requires a JSON Content-Type, got %q", resp.Header.Get("Content-Type")))
			gomega.Expect(compileErr).NotTo(gomega.HaveOccurred(), "invalid JSON schema")
			doc, decodeErr := jsonschema.UnmarshalJSON(bytes.NewReader(resp.RawBody))
			gomega.Expect(decodeErr).NotTo(gomega.HaveOccurred(), "response body is not valid JSON")
			gomega.Expect(compiled.Validate(doc)).To(gomega.Succeed(), "response body does not match schema")
		},
	)
}

// JSONSchema validates any Go value against schema after a JSON round-trip.
// Unlike Schema, it does not inspect HTTP headers or raw body bytes.
func JSONSchema(data, schema any) {
	compiled, compileErr := compileSchema(schema)
	checks.Assert(
		checks.Assertion("schema", "", nil, nil, "value matches JSON schema"),
		func() {
			gomega.Expect(compileErr).NotTo(gomega.HaveOccurred(), "invalid JSON schema")
			raw, err := json.Marshal(data)
			gomega.Expect(err).NotTo(gomega.HaveOccurred(), "value is not JSON-encodable")
			doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
			gomega.Expect(err).NotTo(gomega.HaveOccurred(), "value is not valid JSON")
			gomega.Expect(compiled.Validate(doc)).To(gomega.Succeed(), "value does not match schema")
		},
	)
}

func jsonContentType(header http.Header) bool {
	value := header.Get("Content-Type")
	if value == "" {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(value)
	if err != nil {
		return false
	}
	mediaType = strings.ToLower(mediaType)
	return mediaType == "application/json" || mediaType == "text/json" || strings.HasSuffix(mediaType, "+json")
}

// compileSchema round-trips schema through JSON so YAML-decoded maps, slices
// and numbers normalize to JSON values, then compiles it once per content
// hash. Compile failures are cached too.
func compileSchema(schema interface{}) (*jsonschema.Schema, error) {
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil, fmt.Errorf("encode schema: %w", err)
	}
	key := sha256.Sum256(raw)
	if cached, ok := schemaCache.Load(key); ok {
		result := cached.(schemaResult)
		return result.schema, result.err
	}
	compiled, err := buildSchema(raw)
	result := schemaResult{schema: compiled, err: err}
	actual, _ := schemaCache.LoadOrStore(key, result)
	stored := actual.(schemaResult)
	return stored.schema, stored.err
}

func buildSchema(raw []byte) (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode schema: %w", err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	if err := compiler.AddResource(schemaURL, doc); err != nil {
		return nil, err
	}
	compiled, err := compiler.Compile(schemaURL)
	if err != nil {
		return nil, fmt.Errorf("compile schema: %w", err)
	}
	return compiled, nil
}
