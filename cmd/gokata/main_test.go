package main

import (
	"testing"

	"github.com/denisaditya0/gokata/serve"
)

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

func TestLoopbackBindAndOpenWarning(t *testing.T) {
	for _, addr := range []string{
		"127.0.0.1:8080", "127.0.0.2:8080", "[::1]:8080", "localhost:8080", "LOCALHOST:8080",
	} {
		if !loopbackAddr(addr) {
			t.Errorf("%q should be loopback", addr)
		}
	}
	for _, addr := range []string{"0.0.0.0:8080", ":8080", "[::]:8080", "192.168.1.10:8080"} {
		if loopbackAddr(addr) {
			t.Errorf("%q should not be loopback", addr)
		}
	}
	auth := serve.BasicAuth(map[string]string{"alice": "s3cr3t"}, "gokata")
	if !openBind("0.0.0.0:8080", nil) {
		t.Error("non-loopback bind without auth should warn")
	}
	if openBind("0.0.0.0:8080", auth) {
		t.Error("non-loopback bind with auth should not warn")
	}
	if openBind("127.0.0.1:8080", nil) {
		t.Error("loopback bind without auth should not warn")
	}
}
