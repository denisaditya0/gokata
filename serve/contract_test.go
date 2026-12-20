package serve

import (
	"net/http"
	"testing"
)

// TestV1RouteContract pins the REST /v1 surface frozen at v1.0.0. Additive
// fields and routes may ship in v1.x; existing paths and methods stay put.
func TestV1RouteContract(t *testing.T) {
	s, _ := testServer(t)
	h := s.Handler()

	for _, path := range []string{
		"/healthz",
		"/v1/suite",
		"/v1/suite/journey",
		"/v1/suite/coverage",
		"/v1/suite/mindmap",
		"/v1/suite/keywords",
		"/v1/scenarios",
		"/v1/runs",
		"/v1/runs/trend",
		"/v1/runs/flakes",
	} {
		rec := request(t, h, http.MethodGet, path, "")
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", path, rec.Code)
		}
	}

	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/v1/lint"},
		{http.MethodGet, "/v1/source/rebuild"},
		{http.MethodDelete, "/v1/source/status"},
		{http.MethodGet, "/v1/runs/run-1/cancel"},
		{http.MethodPost, "/v1/runs/run-1"},
	} {
		rec := request(t, h, tc.method, tc.path, "")
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s = %d, want 405 (route must stay registered)", tc.method, tc.path, rec.Code)
		}
	}

	for _, path := range []string{"/suite", "/runs", "/scenarios", "/lint", "/source/status"} {
		rec := request(t, h, http.MethodGet, path, "")
		if rec.Code != http.StatusNotFound {
			t.Errorf("unversioned GET %s = %d, want 404", path, rec.Code)
		}
	}
}
