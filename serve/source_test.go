package serve

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/suite"
	"github.com/denisaditya0/gokata/workspace"
)

func TestSourceHandlers(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(st, suite.Model{})
	if rec := request(t, s.Handler(), "GET", "/v1/source/status", ""); rec.Code != http.StatusNotFound {
		t.Errorf("dev off status = %d", rec.Code)
	}
	if rec := request(t, s.Handler(), "POST", "/v1/source/rebuild", ""); rec.Code != http.StatusNotFound {
		t.Errorf("dev off rebuild = %d", rec.Code)
	}

	repo, sha := gitSuiteFixture(t)
	ws, err := workspace.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.Source = &SourceService{Workspace: ws, Repo: repo, SuitePkg: "./tests/scenarios"}
	rec := request(t, s.Handler(), "GET", "/v1/source/status", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), sha[:12]) {
		t.Errorf("status = %d %s", rec.Code, rec.Body.String())
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/source/rebuild", nil)
	req.Header.Set("Origin", "https://evil.example")
	res := httptest.NewRecorder()
	s.Handler().ServeHTTP(res, req)
	if res.Code != http.StatusForbidden {
		t.Errorf("cross-origin rebuild = %d", res.Code)
	}
}

func TestSourceStatusTracksEditsAndRebuilds(t *testing.T) {
	repo, sha := gitSuiteFixture(t)
	ws, err := workspace.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := &SourceService{Workspace: ws, Repo: repo, SuitePkg: "./tests/scenarios"}
	ctx := context.Background()

	first, err := svc.status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if first.Head != sha[:12] || first.Dirty {
		t.Errorf("status = %+v, want clean HEAD %s", first, sha)
	}
	if err := svc.rebuild(ctx); err != nil {
		t.Fatalf("rebuild: %v", err)
	}

	if err := os.WriteFile(filepath.Join(repo, "dev-note.txt"), []byte("edit"), 0644); err != nil {
		t.Fatal(err)
	}
	second, err := svc.status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !second.Dirty || second.Key == first.Key {
		t.Errorf("edited status = %+v", second)
	}
	if err := svc.rebuild(ctx); err != nil {
		t.Fatalf("rebuild after edit: %v", err)
	}
}
