package serve

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/denisaditya0/gokata/store"
)

func buildArgEchoBinary(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not available")
	}
	dir := t.TempDir()
	source := `package main

import (
	"encoding/json"
	"os"
	"strings"
)

func main() {
	report, seed, flake := "", "", ""
	for _, arg := range os.Args[1:] {
		switch {
		case strings.HasPrefix(arg, "--ginkgo.json-report="):
			report = strings.TrimPrefix(arg, "--ginkgo.json-report=")
		case strings.HasPrefix(arg, "--ginkgo.seed="):
			seed = strings.TrimPrefix(arg, "--ginkgo.seed=")
		case strings.HasPrefix(arg, "--ginkgo.flake-attempts="):
			flake = strings.TrimPrefix(arg, "--ginkgo.flake-attempts=")
		}
	}
	if report == "" {
		os.Exit(2)
	}
	data, _ := json.Marshal(map[string]any{
		"SuiteDescription": "arg-echo",
		"SuiteSucceeded":   true,
		"SuiteConfig":      map[string]any{"RandomSeed": 999},
		"SpecReports":      []any{map[string]any{"LeafNodeText": "Scenario", "State": "passed"}},
		"EchoSeed":         seed,
		"EchoFlakeAttempts": flake,
		"EchoArgs":         os.Args[1:],
	})
	if err := os.WriteFile(report, data, 0644); err != nil {
		os.Exit(3)
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "arg-echo")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", bin, "main.go")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build arg-echo: %v: %s", err, out)
	}
	return bin
}

func TestLocalRunnerPassesSeedAndFlakeAttempts(t *testing.T) {
	bin := buildArgEchoBinary(t)
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runner := &LocalRunner{Store: st, Binary: bin}
	run := store.Run{ID: "run-args", Status: "queued"}
	err = runner.Start(context.Background(), run, RunRequest{
		Mode: "real", Filter: "smoke", Seed: 777, FlakeAttempts: 3,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	stored, err := st.Get(context.Background(), "run-args")
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != "passed" || stored.Seed != 999 {
		t.Errorf("stored run = %+v, want passed with actual report seed 999", stored)
	}
	raw, err := st.GetArtifact(context.Background(), "run-args", "ginkgo.json")
	if err != nil {
		t.Fatal(err)
	}
	var echo struct {
		EchoSeed          string
		EchoFlakeAttempts string
		EchoArgs          []string
	}
	if err := json.Unmarshal(raw, &echo); err != nil {
		t.Fatal(err)
	}
	if echo.EchoSeed != "777" || echo.EchoFlakeAttempts != "3" {
		t.Errorf("runner args = %+v, want seed 777 and flake attempts 3", echo)
	}
	joined := strings.Join(echo.EchoArgs, " ")
	if !strings.Contains(joined, "--ginkgo.label-filter=smoke") || !strings.Contains(joined, "--ginkgo.json-report=") {
		t.Errorf("standard runner args missing: %v", echo.EchoArgs)
	}
}
