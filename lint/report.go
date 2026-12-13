package lint

import (
	"fmt"
	"strings"
)

// Text renders one line per finding plus a summary.
func (r *Report) Text() string {
	var b strings.Builder
	for _, f := range r.Findings {
		mark := "⚠"
		if f.Severity == Error {
			mark = "✗"
		}
		fmt.Fprintf(&b, "%s %s %s: %s\n", mark, f.Code, location(f), f.Message)
	}
	fmt.Fprintf(&b, "\nerrors: %d · warnings: %d\n", r.Errors, r.Warnings)
	return b.String()
}

func location(f Finding) string {
	switch {
	case f.File != "" && f.Line > 0:
		return fmt.Sprintf("%s:%d", f.File, f.Line)
	case f.File != "":
		return f.File
	case f.Where != "":
		return f.Where
	}
	return "-"
}
