// Package validate holds kind-agnostic assertions over Go values (Equal, Exists,
// NotEmpty, GreaterThan, Len, Field, FieldExists, Matches, JSONSchema, JMESPath) and HTTP response assertions
// (status, headers, body text, JSON fields, latency, Schema). Every function
// builds a structured checks.Check and routes it through the checks seam, so
// real runs enforce the assertion and scan/dry runs record it instead. Keyword
// code must use these or checks.Assert, never raw Gomega.
package validate
