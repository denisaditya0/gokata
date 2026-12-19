// Package validate holds the HTTP response assertions: status, headers, body
// text, JSON fields, JMESPath queries, latency and JSON Schema. Every function
// builds a structured checks.Check and routes it through the checks seam, so
// real runs enforce the assertion and scan/dry runs record it instead. Keyword
// code must use these or checks.Assert, never raw Gomega.
package validate
