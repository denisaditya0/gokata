package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/denisaditya0/gokata/events"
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

func TestRunSuiteMergesParallelEventFiles(t *testing.T) {
	dir := t.TempDir()
	scenarios := filepath.Join(dir, "scenarios")
	if err := os.Mkdir(scenarios, 0755); err != nil {
		t.Fatal(err)
	}
	body := "scenarios:\n  - scenario: Login\n    steps:\n      - {endpoint: login, service: auth, condition: success}\n"
	if err := os.WriteFile(filepath.Join(scenarios, "auth.yml"), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}

	base := filepath.Join(dir, "events.jsonl")
	part := base + ".2"
	writeRecord := func(path, name string) {
		line := fmt.Sprintf(`{"type":"scenario_start","timestamp":"2026-12-21T00:00:00Z","data":{"name":%q}}`+"\n", name)
		if err := os.WriteFile(path, []byte(line), 0644); err != nil {
			t.Fatal(err)
		}
	}
	writeRecord(base, "Login")
	writeRecord(part, "Logout")

	if code := runSuite([]string{"--events", base, scenarios}); code != 0 {
		t.Fatalf("runSuite exit = %d", code)
	}
	if _, err := os.Stat(part); !os.IsNotExist(err) {
		t.Errorf("worker event file was not merged: %v", err)
	}
	records, err := events.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Errorf("records = %d, want 2 (base + worker)", len(records))
	}
}
