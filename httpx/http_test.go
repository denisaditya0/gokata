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

func TestResolveURL(t *testing.T) {
	cases := []struct {
		base, target, want string
	}{
		{"http://localhost:8080", "/auth/login", "http://localhost:8080/auth/login"},
		{"http://localhost:8080/api", "/auth/login?x=1", "http://localhost:8080/api/auth/login?x=1"},
		{"http://localhost:8080", "http://other/x", "http://other/x"},
	}
	for _, tc := range cases {
		got, err := resolveURL(tc.base, tc.target)
		if err != nil {
			t.Fatalf("resolveURL(%q, %q): %v", tc.base, tc.target, err)
		}
		if got != tc.want {
			t.Errorf("resolveURL(%q, %q) = %q, want %q", tc.base, tc.target, got, tc.want)
		}
	}
	if _, err := resolveURL("http://localhost", "http://[::1"); err == nil {
		t.Error("bad url should error")
	}
}
