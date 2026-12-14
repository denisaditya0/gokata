package lsp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/denisaditya0/gokata/astx"
)

func testIndex(t *testing.T) (*Index, string) {
	t.Helper()
	root := t.TempDir()
	writeSteps(t, root, "auth", "init.go", `package auth

import "github.com/denisaditya0/gokata/registry"

func init() {
	registry.RegisterConditions("login", "success", "invalid-credentials")
}
`)
	writeSteps(t, root, "auth", "login.go", `package auth

type Steps struct{}

func (s Steps) ExecuteLogin(condition string) {
	switch condition {
	case "success":
	case "invalid-credentials":
	}
}
`)
	writeSteps(t, root, "products", "get_product.go", `package products

type Steps struct{}

func (s Steps) ExecuteGetProduct(condition string) {
	switch condition {
	case "success":
	}
}
`)
	scan, err := astx.ScanDir(filepath.Join(root, "tests", "steps"))
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	return BuildIndex(scan, root), root
}

func writeSteps(t *testing.T, root, service, name, body string) {
	t.Helper()
	dir := filepath.Join(root, "tests", "steps", service)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestIndex(t *testing.T) {
	idx, _ := testIndex(t)
	if got := strings.Join(idx.services, ","); got != "auth,products" {
		t.Errorf("services = %q, want auth,products", got)
	}
	if got := strings.Join(idx.endpointsFor("auth"), ","); got != "login" {
		t.Errorf("auth endpoints = %q, want login", got)
	}
	if got := strings.Join(idx.conditionsFor("auth", "login"), ","); got != "invalid-credentials,success" {
		t.Errorf("login conditions = %q", got)
	}
	source, ok := idx.sourceFor("auth", "login")
	if !ok || !strings.Contains(source, "login.go:") {
		t.Errorf("source = %q, ok = %v", source, ok)
	}
}

func TestStepAt(t *testing.T) {
	text := "- {endpoint: login, service: auth, condition: su"
	ctx := stepAt(text, 0, len(text))
	if ctx.key != "condition" || ctx.partial != "su" {
		t.Errorf("key = %q, partial = %q", ctx.key, ctx.partial)
	}
	if ctx.pairs["endpoint"] != "login" || ctx.pairs["service"] != "auth" {
		t.Errorf("pairs = %v", ctx.pairs)
	}
	prefix := "- {endpoint: "
	ctx = stepAt(prefix, 0, len(prefix))
	if ctx.key != "endpoint" || ctx.partial != "" {
		t.Errorf("empty value: key = %q, partial = %q", ctx.key, ctx.partial)
	}
	done := "- {endpoint: login}"
	ctx = stepAt(done, 0, len(done))
	if ctx.key != "" {
		t.Errorf("completed value: key = %q, want empty", ctx.key)
	}
}

func TestCompletion(t *testing.T) {
	idx, _ := testIndex(t)
	cases := []struct {
		line string
		want string
	}{
		{"- {service: au", "auth"},
		{"- {service: auth, endpoint: ", "login"},
		{"- {endpoint: ", "get-product,login"},
		{"- {service: auth, endpoint: login, condition: ", "invalid-credentials,success"},
	}
	for _, tc := range cases {
		ctx := stepAt(tc.line, 0, len(tc.line))
		var list completionList
		if err := json.Unmarshal(completionResult(idx, ctx), &list); err != nil {
			t.Fatalf("%q: %v", tc.line, err)
		}
		var got []string
		for _, item := range list.Items {
			got = append(got, item.Label)
		}
		if strings.Join(got, ",") != tc.want {
			t.Errorf("%q: items = %v, want %q", tc.line, got, tc.want)
		}
	}
	ctx := stepAt("- {service: auth, endpoint: login, condition: nope", 0, len("- {service: auth, endpoint: login, condition: nope"))
	var list completionList
	if err := json.Unmarshal(completionResult(idx, ctx), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 0 {
		t.Errorf("items = %v, want none", list.Items)
	}
}

func TestDefinition(t *testing.T) {
	idx, root := testIndex(t)
	// The cursor can sit on `endpoint`, which precedes `service` on the line.
	line := "- {endpoint: login, service: auth, condition: success}"
	var loc location
	if err := json.Unmarshal(definitionResult(idx, line, 0), &loc); err != nil {
		t.Fatalf("definition: %v", err)
	}
	if !strings.HasSuffix(loc.URI, "/auth/login.go") {
		t.Errorf("uri = %q", loc.URI)
	}
	path := filepath.Join(root, "tests", "steps", "auth", "login.go")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("resolved file missing: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	wantLine := 0
	for i, row := range strings.Split(string(raw), "\n") {
		if strings.Contains(row, "ExecuteLogin") {
			wantLine = i
		}
	}
	if loc.Range.Start.Line != wantLine {
		t.Errorf("line = %d, want %d", loc.Range.Start.Line, wantLine)
	}
	if got := string(definitionResult(idx, "- {service: auth", 0)); got != "null" {
		t.Errorf("service-only definition = %s, want null", got)
	}
}

func TestServeFrames(t *testing.T) {
	idx, _ := testIndex(t)
	var in bytes.Buffer
	writeRequest(&in, "1", "initialize", nil)
	writeRequest(&in, "", "textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{
			"uri":  "file:///scenarios/auth.yml",
			"text": "scenarios:\n  - {endpoint: login, service: auth, condition: su}\n",
		},
	})
	params := map[string]any{
		"textDocument": map[string]any{"uri": "file:///scenarios/auth.yml"},
		"position":     map[string]any{"line": 1, "character": 50},
	}
	writeRequest(&in, "2", "textDocument/completion", params)
	writeRequest(&in, "3", "textDocument/definition", params)
	writeRequest(&in, "4", "shutdown", nil)
	writeRequest(&in, "", "exit", nil)

	var out bytes.Buffer
	if err := Serve(&in, &out, io.Discard, idx); err != nil {
		t.Fatalf("serve: %v", err)
	}
	bodies := readFrames(t, out.Bytes())
	if len(bodies) != 4 {
		t.Fatalf("got %d responses, want 4: %q", len(bodies), out.String())
	}
	wantIDs := []string{"1", "2", "3", "4"}
	for i, body := range bodies {
		var resp response
		if err := json.Unmarshal(body, &resp); err != nil {
			t.Fatalf("response %d: %v", i, err)
		}
		var id string
		if err := json.Unmarshal(resp.ID, &id); err != nil {
			t.Fatal(err)
		}
		if resp.JSONRPC != "2.0" || id != wantIDs[i] {
			t.Errorf("response %d = %s", i, body)
		}
	}
	if !bytes.Contains(bodies[1], []byte("success")) {
		t.Errorf("completion = %s", bodies[1])
	}
	if !bytes.Contains(bodies[2], []byte("login.go")) {
		t.Errorf("definition = %s", bodies[2])
	}
}

func writeRequest(w io.Writer, id, method string, params any) {
	req := map[string]any{"jsonrpc": "2.0", "method": method}
	if id != "" {
		req["id"] = id
	}
	if params != nil {
		req["params"] = params
	}
	body, _ := json.Marshal(req)
	fmt.Fprintf(w, "Content-Length: %d\r\n\r\n%s", len(body), body)
}

func readFrames(t *testing.T, raw []byte) [][]byte {
	t.Helper()
	r := bufio.NewReader(bytes.NewReader(raw))
	var bodies [][]byte
	for {
		length := 0
		for {
			line, err := r.ReadString('\n')
			if err == io.EOF {
				return bodies
			}
			if err != nil {
				t.Fatal(err)
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				break
			}
			if strings.HasPrefix(strings.ToLower(line), "content-length:") {
				value := strings.TrimSpace(line[len("content-length:"):])
				n, err := strconv.Atoi(value)
				if err != nil {
					t.Fatal(err)
				}
				length = n
			}
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(r, body); err != nil {
			t.Fatal(err)
		}
		bodies = append(bodies, body)
	}
}
