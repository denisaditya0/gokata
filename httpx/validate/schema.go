package validate

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/denisaditya0/gokata/checks"
	"github.com/denisaditya0/gokata/httpx/response"
	"github.com/onsi/gomega"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

const schemaURL = "mem://response-schema.json"

// Schema asserts the decoded response body validates against schema, a JSON
// Schema value as decoded from JSON or YAML (typically map[string]any).
func Schema(resp *response.Response, schema interface{}) {
	resp = emptyIfNil(resp)
	compiled, err := compileSchema(schema)
	checks.Assert(
		checks.Assertion("schema", "", nil, nil, "body matches schema"),
		func() {
			gomega.Expect(err).NotTo(gomega.HaveOccurred(), "invalid JSON schema")
			gomega.Expect(compiled.Validate(resp.Body)).To(gomega.Succeed(),
				"response body should match schema")
		},
	)
}

// compileSchema round-trips schema through JSON so YAML-decoded numbers and
// maps normalize to JSON values, then compiles it as one self-contained
// resource.
func compileSchema(schema interface{}) (*jsonschema.Schema, error) {
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil, fmt.Errorf("encode schema: %w", err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode schema: %w", err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(schemaURL, doc); err != nil {
		return nil, err
	}
	return c.Compile(schemaURL)
}
