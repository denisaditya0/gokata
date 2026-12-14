package serve

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/denisaditya0/gokata/store"
)

func TestReportHTMLFormat(t *testing.T) {
	s, _ := testServer(t)
	ctx := context.Background()
	if err := s.Store.Put(ctx, store.Run{ID: "run-1", Status: "passed"}); err != nil {
		t.Fatal(err)
	}
	raw := `{"suiteDescription":"ref","suiteSucceeded":true,"specReports":[{"leafNodeText":"Login","state":"passed"}]}`
	if err := s.Store.PutArtifact(ctx, "run-1", "ginkgo.json", []byte(raw)); err != nil {
		t.Fatal(err)
	}
	rec := request(t, s.Handler(), "GET", "/v1/runs/run-1/report?format=html", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("html report = %d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
		t.Errorf("Content-Type = %q", got)
	}
	if !strings.Contains(rec.Body.String(), "<!DOCTYPE html>") || !strings.Contains(rec.Body.String(), "Login") {
		t.Errorf("html body = %s", rec.Body.String())
	}
}
