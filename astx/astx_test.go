package astx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanReferenceKeywords(t *testing.T) {
	scan, err := ScanDir("../tests/steps")
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(scan.Keywords) != 3 {
		t.Fatalf("got %d keywords, want 3: %v", len(scan.Keywords), endpointList(scan.Keywords))
	}

	login := find(t, scan, "auth", "login")
	assertStrings(t, "declared", login.Declared, "success", "invalid-credentials")
	assertStrings(t, "conditions", login.Conditions, "success", "invalid-credentials")
	assertStrings(t, "produces", login.Produces, "token")
	assertStrings(t, "fixtures", login.Fixtures, "username", "password")
	assertKinds(t, login.Asserts, "status", "not-empty", "status") // union across branches
	assertBranches(t, login, "success", "invalid-credentials")
	assertKinds(t, login.Branches[0].Asserts, "status", "not-empty")
	assertKinds(t, login.Branches[1].Asserts, "status")
	if got := login.Branches[0].Asserts[0].Expected; got != int64(200) {
		t.Errorf("success status expected = %v, want 200", got)
	}
	if got := login.Branches[1].Asserts[0].Expected; got != int64(400) {
		t.Errorf("invalid-credentials status expected = %v, want 400", got)
	}
	if !strings.Contains(login.Source, "login.go:") {
		t.Errorf("source = %q, want login.go:<line>", login.Source)
	}

	get := find(t, scan, "products", "get-product")
	assertStrings(t, "conditions", get.Conditions, "success", "not-found")
	assertStrings(t, "requires", get.Requires, "token")
	assertStrings(t, "fixtures", get.Fixtures, "product_id")
	assertStrings(t, "produces", get.Produces, "product_title")
	assertKinds(t, get.Asserts, "status", "not-empty", "status")
	assertBranches(t, get, "success", "not-found")

	search := find(t, scan, "products", "search-products")
	assertStrings(t, "conditions", search.Conditions, "success", "no-results")
	assertStrings(t, "fixtures", search.Fixtures, "search_query")
	assertStrings(t, "produces", search.Produces, "search_total")
	assertKinds(t, search.Asserts, "status", "jmespath", "gt", "jmespath") // 200 shared → deduped
	assertBranches(t, search, "success", "no-results")

	if len(scan.Findings) != 0 {
		t.Errorf("findings = %v, want none", scan.Findings)
	}
}

func TestRawGomegaIsK006(t *testing.T) {
	dir := tempSteps(t, "auth", `package auth

import (
	. "github.com/onsi/gomega"
	"github.com/denisaditya0/gokata/httpx/request"
)

func (s Steps) ExecuteLogin(condition string) {
	resp, _ := request.New("GET", "/x").Build()
	Expect(resp.StatusCode).To(Equal(200))
}
`)
	scan, err := ScanDir(dir)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(scan.Findings) != 1 || scan.Findings[0].Code != "K006" {
		t.Fatalf("findings = %v, want one K006", scan.Findings)
	}
	if scan.Findings[0].Line != 10 {
		t.Errorf("line = %d, want 10", scan.Findings[0].Line)
	}
}

func TestNonLiteralCaseIsK007(t *testing.T) {
	dir := tempSteps(t, "x", `package x

func (s Steps) ExecuteThing(condition string) {
	ctx := Ctx()
	ctx.Set("key", 1)
	switch condition {
	case condition:
	}
}
`)
	scan, err := ScanDir(dir)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	kw := scan.Keywords[0]
	if len(kw.Conditions) != 0 {
		t.Errorf("conditions = %v, want none (non-literal case)", kw.Conditions)
	}
	if len(scan.Findings) != 1 || scan.Findings[0].Code != "K007" {
		t.Errorf("findings = %v, want one K007", scan.Findings)
	}
}

func TestMultipleLiteralsPerCase(t *testing.T) {
	dir := tempSteps(t, "x", `package x

func (s Steps) ExecuteThing(condition string) {
	switch condition {
	case "a", "b":
	}
}
`)
	scan, err := ScanDir(dir)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	assertStrings(t, "conditions", scan.Keywords[0].Conditions, "a", "b")
}

func TestNonContextReceiverIsIgnored(t *testing.T) {
	dir := tempSteps(t, "x", `package x

import "net/http"

func (s Steps) ExecuteThing(condition string) {
	ctx := Ctx()
	h := http.Header{}
	h.Set("x-trace", "1")
	switch condition {
	case "ok":
		ctx.Set("real", 1)
	}
}
`)
	scan, err := ScanDir(dir)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	kw := scan.Keywords[0]
	assertStrings(t, "produces", kw.Produces, "real")
}

func TestSharedAssertIsDedupedInRollup(t *testing.T) {
	dir := tempSteps(t, "x", `package x

import (
	"github.com/denisaditya0/gokata/httpx/request"
	"github.com/denisaditya0/gokata/validate"
)

func (s Steps) ExecuteThing(condition string) {
	resp, _ := request.New("GET", "/x").Build()
	switch condition {
	case "a", "b":
		validate.StatusCode(resp, 200)
	}
}
`)
	scan, err := ScanDir(dir)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	kw := scan.Keywords[0]
	if len(kw.Branches) != 2 {
		t.Fatalf("branches = %d, want 2", len(kw.Branches))
	}
	if len(kw.Asserts) != 1 {
		t.Errorf("flat asserts = %d, want 1 (deduped): %v", len(kw.Asserts), assertKindsOf(kw.Asserts))
	}
}

func TestUnnamedConditionParamIsK007(t *testing.T) {
	dir := tempSteps(t, "x", `package x

func (s Steps) ExecuteThing(string) {}
`)
	scan, err := ScanDir(dir)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(scan.Findings) != 1 {
		t.Fatalf("findings = %v, want one", scan.Findings)
	}
	f := scan.Findings[0]
	if f.Code != "K007" || !strings.Contains(f.Message, "unnamed") {
		t.Errorf("finding = %+v, want K007 about an unnamed parameter", f)
	}
}

func TestScanValidatePackageCalls(t *testing.T) {
	dir := tempSteps(t, "x", `package x

import "github.com/denisaditya0/gokata/validate"

func (s Steps) ExecuteThing(condition string) {
	resp := fetch()
	switch condition {
	case "ok":
		validate.StatusCode(resp, 200)
		validate.Header(resp, "X-Trace", "t-1")
		validate.Contains(resp, "item")
		validate.Regex(resp, "id")
		validate.Length(resp.Body, "items", 3)
		validate.Latency(resp, 250)
		validate.Schema(resp, map[string]any{"type": "object"})
		validate.Eventually(fetch, timeout, interval, check)
	}
}
`)
	scan, err := ScanDir(dir)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	kw := scan.Keywords[0]
	assertKinds(t, kw.Branches[0].Asserts,
		"status", "header", "contains", "regex", "length", "latency", "schema", "eventually")
	if got := kw.Branches[0].Asserts[1].Path; got != "X-Trace" {
		t.Errorf("header path = %q, want X-Trace", got)
	}
	if got := kw.Branches[0].Asserts[5].Expected; got != int64(250) {
		t.Errorf("latency expected = %v, want 250", got)
	}
	for _, f := range scan.Findings {
		if f.Code == "K006" {
			t.Errorf("validate.* call flagged as raw Gomega: %+v", f)
		}
	}
}

func TestNestedSwitchIsK007(t *testing.T) {
	dir := tempSteps(t, "x", `package x

func (s Steps) ExecuteThing(condition string) {
	switch condition {
	case "a":
		switch condition {
		case "b":
		}
	}
}
`)
	scan, err := ScanDir(dir)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	found := false
	for _, f := range scan.Findings {
		if f.Code == "K007" && strings.Contains(f.Message, "nested switch") {
			found = true
		}
	}
	if !found {
		t.Errorf("findings = %v, want K007 about the nested switch", scan.Findings)
	}
}

func TestCamelToKebab(t *testing.T) {
	cases := map[string]string{
		"GetProduct":     "get-product",
		"SearchProducts": "search-products",
		"GetHTTPStatus":  "get-http-status",
		"GetHTTP2Status": "get-http2-status",
		"GetV2User":      "get-v2-user",
		"GetS3Bucket":    "get-s3-bucket",
		"ListV1Items":    "list-v1-items",
		"Login":          "login",
	}
	for in, want := range cases {
		if got := CamelToKebab(in); got != want {
			t.Errorf("CamelToKebab(%q) = %q, want %q", in, got, want)
		}
	}
}

func tempSteps(t *testing.T, service, body string) string {
	t.Helper()
	base := t.TempDir()
	dir := filepath.Join(base, "steps", "service", service)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kw.go"), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(base, "steps")
}

func find(t *testing.T, scan *Scan, service, endpoint string) Keyword {
	t.Helper()
	for _, kw := range scan.Keywords {
		if kw.Service == service && kw.Endpoint == endpoint {
			return kw
		}
	}
	t.Fatalf("keyword %s/%s not found in %v", service, endpoint, endpointList(scan.Keywords))
	return Keyword{}
}

func assertStrings(t *testing.T, field string, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s = %v, want %v", field, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s = %v, want %v", field, got, want)
		}
	}
}

func assertKinds(t *testing.T, asserts []Assert, want ...string) {
	t.Helper()
	if len(asserts) != len(want) {
		t.Fatalf("asserts = %d (%v), want %d (%v)", len(asserts), assertKindsOf(asserts), len(want), want)
	}
	for i := range want {
		if asserts[i].Kind != want[i] {
			t.Fatalf("assert[%d].kind = %q, want %q", i, asserts[i].Kind, want[i])
		}
	}
}

func assertBranches(t *testing.T, kw Keyword, want ...string) {
	t.Helper()
	if len(kw.Branches) != len(want) {
		t.Fatalf("%s/%s branches = %d, want %d", kw.Service, kw.Endpoint, len(kw.Branches), len(want))
	}
	for i := range want {
		if kw.Branches[i].Condition != want[i] {
			t.Fatalf("branch[%d] = %q, want %q", i, kw.Branches[i].Condition, want[i])
		}
	}
}

func assertKindsOf(asserts []Assert) []string {
	out := make([]string, len(asserts))
	for i, a := range asserts {
		out[i] = a.Kind
	}
	return out
}

func endpointList(kws []Keyword) []string {
	out := make([]string, len(kws))
	for i, kw := range kws {
		out[i] = kw.Service + "/" + kw.Endpoint
	}
	return out
}
