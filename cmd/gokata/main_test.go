package main

import "testing"

func TestResolveVersion(t *testing.T) {
	cases := []struct {
		name, stamped, build, want string
	}{
		{"ldflags wins", "v0.7.0", "v0.6.0", "v0.7.0"},
		{"build info fallback", devVersion, "v0.7.0", "v0.7.0"},
		{"devel build", devVersion, "(devel)", devVersion},
		{"empty build info", devVersion, "", devVersion},
		{"empty stamped", "", "v0.7.0", "v0.7.0"},
	}
	for _, tc := range cases {
		if got := resolveVersion(tc.stamped, tc.build); got != tc.want {
			t.Errorf("%s: resolveVersion(%q, %q) = %q, want %q", tc.name, tc.stamped, tc.build, got, tc.want)
		}
	}
}
