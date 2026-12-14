package httpx

import (
	"strings"
	"testing"
)

func TestRedactJSONFallbackMasksText(t *testing.T) {
	cases := []string{
		"password=hunter22",
		"Authorization: Bearer abcdefghijklmnopqrst",
		"https://user:hunter22@example.com/x",
	}
	for _, raw := range cases {
		out := string(redactJSON(nil, []byte(raw)))
		if strings.Contains(out, "hunter22") || strings.Contains(out, "abcdefghijklmnopqrst") {
			t.Errorf("%q was not redacted: %q", raw, out)
		}
	}
}
