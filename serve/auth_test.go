package serve

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestBasicAuth(t *testing.T) {
	protected := BasicAuth(map[string]string{"alice": "s3cr3t"}, `gokata "test"`)(http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) },
	))

	rec := httptest.NewRecorder()
	protected.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/suite", nil))
	if rec.Code != 401 || !strings.Contains(rec.Header().Get("WWW-Authenticate"), `realm="gokata 'test'"`) {
		t.Fatalf("missing credentials = %d %q", rec.Code, rec.Header().Get("WWW-Authenticate"))
	}

	req := httptest.NewRequest("GET", "/v1/suite", nil)
	req.SetBasicAuth("alice", "wrong")
	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("wrong password = %d", rec.Code)
	}

	req = httptest.NewRequest("GET", "/v1/suite", nil)
	req.SetBasicAuth("unknown", "s3cr3t")
	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, req)
	if rec.Code != 401 || strings.Contains(rec.Body.String(), "s3cr3t") {
		t.Fatalf("unknown user = %d %q", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest("GET", "/v1/suite", nil)
	req.SetBasicAuth("alice", "s3cr3t")
	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("valid credentials = %d", rec.Code)
	}
}

func TestBasicAuthFromEnv(t *testing.T) {
	t.Setenv("GOKATA_AUTH_PASSWORD_FILE", "")
	t.Setenv("GOKATA_AUTH_USER", "alice")
	t.Setenv("GOKATA_AUTH_PASSWORD", "s3cr3t")
	if mw, err := BasicAuthFromEnv(); err != nil || mw == nil {
		t.Fatalf("both variables set must enable auth: %v", err)
	}
	t.Setenv("GOKATA_AUTH_PASSWORD", "")
	if mw, err := BasicAuthFromEnv(); err == nil || mw != nil {
		t.Fatalf("half-configured auth must fail closed: %v, %v", mw, err)
	}
	t.Setenv("GOKATA_AUTH_USER", "")
	if mw, err := BasicAuthFromEnv(); err != nil || mw != nil {
		t.Fatalf("neither variable set must leave auth off: %v", err)
	}
}

func TestBasicAuthPasswordFile(t *testing.T) {
	path := t.TempDir() + "/password"
	if err := os.WriteFile(path, []byte("from-file\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOKATA_AUTH_USER", "alice")
	t.Setenv("GOKATA_AUTH_PASSWORD", "")
	t.Setenv("GOKATA_AUTH_PASSWORD_FILE", path)
	mw, err := BasicAuthFromEnv()
	if err != nil || mw == nil {
		t.Fatalf("password file must enable auth: %v", err)
	}

	req := httptest.NewRequest("GET", "/v1/suite", nil)
	req.SetBasicAuth("alice", "from-file")
	rec := httptest.NewRecorder()
	mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("password from file = %d", rec.Code)
	}
}

func TestServerAppliesAuth(t *testing.T) {
	s, _ := testServer(t)
	s.Auth = BasicAuth(map[string]string{"alice": "s3cr3t"}, "gokata")
	rec := request(t, s.Handler(), "GET", "/v1/suite", "")
	if rec.Code != 401 {
		t.Fatalf("unauthenticated suite = %d", rec.Code)
	}
}

func TestHealthzBypassesAuth(t *testing.T) {
	s, _ := testServer(t)
	s.Auth = BasicAuth(map[string]string{"alice": "s3cr3t"}, "gokata")
	rec := request(t, s.Handler(), "GET", "/healthz", "")
	if rec.Code != http.StatusOK || rec.Body.String() != "ok\n" {
		t.Fatalf("healthz = %d %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("healthz is missing security headers")
	}
}
