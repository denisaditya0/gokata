package serve

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPprofIsOptInAndAuthenticated(t *testing.T) {
	s, _ := testServer(t)
	rec := request(t, s.Handler(), "GET", "/debug/pprof/", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("disabled pprof = %d", rec.Code)
	}
	s.Pprof = true
	rec = request(t, s.Handler(), "GET", "/debug/pprof/", "")
	if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
		t.Fatalf("enabled pprof = %d %q", rec.Code, rec.Body.String())
	}
	s.Auth = BasicAuth(map[string]string{"alice": "s3cr3t"}, "gokata")
	rec = request(t, s.Handler(), "GET", "/debug/pprof/", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated pprof = %d", rec.Code)
	}
	req := httptest.NewRequest("GET", "/debug/pprof/", nil)
	req.SetBasicAuth("alice", "s3cr3t")
	rec2 := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec2, req)
	if rec2.Code != http.StatusOK {
		t.Fatalf("authenticated pprof = %d %s", rec2.Code, rec2.Body.String())
	}
}
