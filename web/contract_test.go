package webui

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/denisaditya0/gokata/serve"
	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/suite"
)

// TestWebAgainstRealServe pins the REST wire shapes the web app consumes.
func TestWebAgainstRealServe(t *testing.T) {
	st, err := store.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	run := store.Run{
		ID: "run-1", SHA: "abcdef1234567", Status: "passed",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		Labels: map[string][]string{"tier": {"smoke"}},
	}
	if err := st.Put(ctx, run); err != nil {
		t.Fatal(err)
	}
	report := []byte(`{"suiteDescription":"S","suiteSucceeded":true,"specReports":[{"leafNodeText":"Login","state":"passed"}]}`)
	if err := st.PutArtifact(ctx, "run-1", "ginkgo.json", report); err != nil {
		t.Fatal(err)
	}

	model := suite.BuildModel([]suite.Scenario{{
		Name: "Login", Service: "auth",
		Labels: map[string][]string{"tier": {"smoke"}, "token": {"abc123"}},
		Steps: []suite.Step{
			{Service: "auth", Endpoint: "login", Condition: "success"},
		},
	}})
	api := httptest.NewServer(serve.New(st, model).Handler())
	defer api.Close()
	web := httptest.NewServer(New(api.URL))
	defer web.Close()

	cases := []struct{ path, want string }{
		{"/", "/login"},
		{"/?tier=smoke", `<option value="smoke" selected>`},
		{"/runs", "run-1"},
		{"/runs/run-1", "Event timeline"},
		{"/runs/run-1/report?format=html", "S"},
		{"/trend", "Trend"},
		{"/flakes", "Flakes"},
		{"/scenarios", "Login"},
	}
	for _, tc := range cases {
		resp, err := http.Get(web.URL + tc.path)
		if err != nil {
			t.Errorf("GET %s: %v", tc.path, err)
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s = %d: %s", tc.path, resp.StatusCode, body)
			continue
		}
		if !strings.Contains(string(body), tc.want) {
			t.Errorf("GET %s missing %q: %s", tc.path, tc.want, body)
		}
		withoutAllowed := strings.ReplaceAll(string(body), `<script src="/static/flow.js" defer></script>`, "")
		withoutAllowed = strings.ReplaceAll(withoutAllowed, `<script src="/static/live.js" defer></script>`, "")
		if strings.Contains(withoutAllowed, "<script") {
			t.Errorf("GET %s contains unexpected client-side code", tc.path)
		}
	}
}
