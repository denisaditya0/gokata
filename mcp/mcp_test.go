package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/denisaditya0/gokata/serve"
	"github.com/denisaditya0/gokata/store"
)

type fakeRunner struct {
	store store.Store
	modes []string
}

func (f *fakeRunner) Start(ctx context.Context, run store.Run, req serve.RunRequest) error {
	f.modes = append(f.modes, req.Mode)
	run.Status = "passed"
	run.UpdatedAt = time.Now().UTC()
	if err := f.store.Put(ctx, run); err != nil {
		return err
	}
	if err := f.store.PutArtifact(ctx, run.ID, "ginkgo.json", []byte(`{"suiteDescription":"reference","suiteSucceeded":true}`)); err != nil {
		return err
	}
	return f.store.PutArtifact(ctx, run.ID, "events.jsonl", []byte(""))
}

func (f *fakeRunner) Cancel(ctx context.Context, id string) error { return nil }

func testServer(t *testing.T) (*Server, *fakeRunner) {
	t.Helper()
	root := t.TempDir()
	write(t, filepath.Join(root, "tests", "steps", "auth", "login.go"), `package auth

type Steps struct{}

func (s Steps) ExecuteLogin(condition string) {
	switch condition {
	case "success":
	}
}
`)
	write(t, filepath.Join(root, "tests", "steps", "products", "get_product.go"), `package products

type Steps struct{}

func (s Steps) ExecuteGetProduct(condition string) {
	switch condition {
	case "success":
	}
}
`)
	write(t, filepath.Join(root, "scenarios", "auth.yml"), `scenarios:
  - scenario: Login
    service: auth
    steps:
      - {endpoint: login, service: auth, condition: success}
`)
	st, err := store.NewFS(filepath.Join(root, "reports"))
	if err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{store: st}
	return &Server{
		Store:        st,
		Runner:       runner,
		ScenariosDir: filepath.Join(root, "scenarios"),
		StepsDir:     filepath.Join(root, "tests", "steps"),
		Version:      "test",
	}, runner
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func textOf(result toolResult) string {
	if len(result.Content) == 0 {
		return ""
	}
	return result.Content[0].Text
}

func TestListStepsAndValidate(t *testing.T) {
	srv, _ := testServer(t)
	steps := srv.callTool(callParams{Name: "list_steps"})
	if steps.IsError || !strings.Contains(textOf(steps), "auth/login") {
		t.Fatalf("list_steps: %+v", steps)
	}
	filtered := srv.callTool(callParams{Name: "list_steps", Arguments: json.RawMessage(`{"service":"products"}`)})
	if filtered.IsError || !strings.Contains(textOf(filtered), "products/get-product") ||
		strings.Contains(textOf(filtered), "auth/login") {
		t.Fatalf("filtered list_steps: %+v", filtered)
	}
	validate := srv.callTool(callParams{Name: "validate"})
	if validate.IsError {
		t.Fatalf("validate: %s", textOf(validate))
	}
}

func TestRunAndReportTools(t *testing.T) {
	srv, runner := testServer(t)
	dry := srv.callTool(callParams{Name: "dry_run", Arguments: json.RawMessage(`{"filter":"smoke"}`)})
	if dry.IsError || !strings.Contains(textOf(dry), "status: passed") {
		t.Fatalf("dry_run: %+v", dry)
	}
	if len(runner.modes) != 1 || runner.modes[0] != "dry" {
		t.Errorf("modes = %v, want [dry]", runner.modes)
	}
	real := srv.callTool(callParams{Name: "trigger_run"})
	if real.IsError {
		t.Fatalf("trigger_run: %s", textOf(real))
	}
	if len(runner.modes) != 2 || runner.modes[1] != "real" {
		t.Errorf("modes = %v, want [dry real]", runner.modes)
	}
	report := srv.callTool(callParams{Name: "get_report"})
	if report.IsError || !strings.Contains(textOf(report), "reference") {
		t.Fatalf("get_report: %+v", report)
	}
	jsonReport := srv.callTool(callParams{Name: "get_report", Arguments: json.RawMessage(`{"format":"json"}`)})
	if jsonReport.IsError || !json.Valid([]byte(textOf(jsonReport))) {
		t.Fatalf("json report: %+v", jsonReport)
	}
	htmlReport := srv.callTool(callParams{Name: "get_report", Arguments: json.RawMessage(`{"format":"html"}`)})
	if htmlReport.IsError || !strings.Contains(textOf(htmlReport), "<!DOCTYPE html>") {
		t.Fatalf("html report: %+v", htmlReport)
	}
	pdf := srv.callTool(callParams{Name: "get_report", Arguments: json.RawMessage(`{"format":"pdf"}`)})
	if !pdf.IsError || !strings.Contains(textOf(pdf), "unsupported format") {
		t.Fatalf("pdf must stay unsupported: %+v", pdf)
	}
}

func TestRunToolsRejectParallelProcs(t *testing.T) {
	srv, _ := testServer(t)
	ctx := context.Background()
	before, err := srv.Store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"dry_run", "trigger_run"} {
		result := srv.callTool(callParams{Name: name, Arguments: json.RawMessage(`{"procs":4}`)})
		if !result.IsError || !strings.Contains(textOf(result), "parallel procs") {
			t.Errorf("%s: %+v", name, result)
		}
	}
	after, err := srv.Store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Errorf("rejected runs left an orphan: %d -> %d", len(before), len(after))
	}
}

func TestGetFlakesTool(t *testing.T) {
	srv, _ := testServer(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	for i, state := range []string{"passed", "failed", "passed"} {
		id := fmt.Sprintf("run-%d", i)
		status := "passed"
		if state == "failed" {
			status = "failed"
		}
		run := store.Run{ID: id, Status: status, CreatedAt: base.Add(time.Duration(i) * time.Hour)}
		if err := srv.Store.Put(ctx, run); err != nil {
			t.Fatal(err)
		}
		raw := fmt.Sprintf(`{"suiteDescription":"ref","suiteSucceeded":%t,"specReports":[{"leafNodeText":"Get product","state":%q}]}`, state == "passed", state)
		if err := srv.Store.PutArtifact(ctx, id, "ginkgo.json", []byte(raw)); err != nil {
			t.Fatal(err)
		}
	}
	got := srv.callTool(callParams{Name: "get_flakes", Arguments: json.RawMessage(`{"window":3,"minRuns":3}`)})
	if got.IsError || !strings.Contains(textOf(got), "Get product") ||
		!strings.Contains(textOf(got), "2 passed, 1 failed") {
		t.Fatalf("get_flakes: %+v", got)
	}
	empty := srv.callTool(callParams{Name: "get_flakes", Arguments: json.RawMessage(`{"window":1,"minRuns":3}`)})
	if empty.IsError || !strings.Contains(textOf(empty), "no flaky scenarios") {
		t.Fatalf("empty flakes: %+v", empty)
	}
}

func TestToolErrorsStayInBand(t *testing.T) {
	srv, _ := testServer(t)
	if got := srv.callTool(callParams{Name: "bogus"}); !got.IsError {
		t.Error("unknown tool must be an error result")
	}
	srv.Runner = nil
	if got := srv.callTool(callParams{Name: "dry_run"}); !got.IsError {
		t.Error("missing runner must be an error result")
	}
	srv.Store = nil
	if got := srv.callTool(callParams{Name: "get_report"}); !got.IsError {
		t.Error("missing store must be an error result")
	}
}

func TestServeProtocol(t *testing.T) {
	srv, _ := testServer(t)
	var in bytes.Buffer
	in.WriteString("{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\",\"params\":{}}\n")
	in.WriteString("{\"jsonrpc\":\"2.0\",\"id\":2,\"method\":\"tools/list\"}\n")
	in.WriteString("{\"jsonrpc\":\"2.0\",\"id\":4,\"method\":\"ping\"}\n")
	in.WriteString("not json\n")
	in.WriteString("{\"jsonrpc\":\"2.0\",\"id\":3,\"method\":\"bogus\"}\n")
	in.WriteString("{\"jsonrpc\":\"2.0\",\"method\":\"notifications/initialized\"}\n")
	var out bytes.Buffer
	if err := Serve(&in, &out, io.Discard, srv); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 5 {
		t.Fatalf("got %d messages, want 5: %s", len(lines), out.String())
	}
	var responses []response
	for _, line := range lines {
		var resp response
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			t.Fatalf("invalid response %q: %v", line, err)
		}
		responses = append(responses, resp)
	}
	for i, want := range []string{"1", "2", "4", "null", "3"} {
		if string(responses[i].ID) != want {
			t.Errorf("response %d id = %s, want %s", i, responses[i].ID, want)
		}
	}
	if string(responses[2].Result) != "{}" {
		t.Errorf("ping result = %s", responses[2].Result)
	}
	if responses[3].Error == nil || responses[3].Error.Code != -32700 {
		t.Errorf("parse error = %+v", responses[3].Error)
	}
	if responses[4].Error == nil || responses[4].Error.Code != -32601 {
		t.Errorf("unknown method = %+v", responses[4].Error)
	}
	var list toolsListResult
	if err := json.Unmarshal(responses[1].Result, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Tools) != 6 {
		t.Errorf("tools = %d, want 6", len(list.Tools))
	}
}
