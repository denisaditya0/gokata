package webui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/graph"
	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/suite"
	"github.com/denisaditya0/gokata/workspace"
)

type fakeAPI struct {
	t              testing.TB
	auth           string
	scenarioStatus int
	scenarioBody   string
	unauthorized   bool
	sourceStatus   *SourceStatus
	rebuildStatus  int
	runStatus      string
	eventHold      bool
	runsQuery      url.Values
	journeyProject string
}

func (f *fakeAPI) status() string {
	if f.runStatus == "" {
		return "passed"
	}
	return f.runStatus
}

var fixtureTime = time.Date(2026, 12, 15, 10, 30, 0, 0, time.UTC)

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.auth = r.Header.Get("Authorization")
	if f.unauthorized {
		w.Header().Set("WWW-Authenticate", `Basic realm="gokata"`)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, "unauthorized")
		return
	}
	path := r.URL.Path
	switch {
	case path == "/v1/suite/journey":
		f.journeyProject = r.URL.Query().Get("project")
		name := "Login"
		if f.journeyProject != "" {
			name = "Login-" + f.journeyProject
		}
		f.writeJSON(w, graph.Journey{
			Scenarios: []graph.Scenario{{
				Name: name, Service: "auth", Services: []string{"auth"},
				Labels: []string{"tier:smoke"}, LabelGroups: map[string][]string{"tier": {"smoke"}},
				Steps: []graph.Step{{Node: "n1", Service: "auth", Endpoint: "login", Condition: "success",
					Asserts: []suite.Assert{{Kind: "status", Expected: 200}}}},
			}},
			Services: []string{"auth"},
			Nodes:    []graph.Node{{ID: "n1", Label: "login/success", Service: "auth", Endpoint: "login", Condition: "success"}},
		})
	case path == "/v1/suite/coverage":
		f.writeJSON(w, graph.Coverage{
			Conditions: []graph.ConditionCoverage{{
				Service: "auth", Endpoint: "login", Condition: "unused-condition",
			}},
			UnreferencedConditions: 1,
		})
	case path == "/v1/runs/trend":
		f.writeJSON(w, map[string]any{"buckets": []map[string]any{{
			"from": fixtureTime, "to": fixtureTime, "runs": 3, "runPassed": 2,
			"runFailed": 1, "runPassRate": 0.66, "specPassRate": 0.8,
		}}})
	case path == "/v1/runs/flakes":
		f.writeJSON(w, map[string]any{"flakes": []map[string]any{{
			"name": "Login", "runs": 3, "passed": 1, "failed": 2,
			"states": []string{"passed", "failed", "passed"},
		}}})
	case path == "/v1/runs":
		f.runsQuery = r.URL.Query()
		w.Header().Set("X-Total-Count", "2")
		f.writeJSON(w, []store.Run{{
			ID: "run-1", Status: "passed", SHA: "abcdef1234567",
			CreatedAt: fixtureTime, UpdatedAt: fixtureTime,
			Labels: map[string][]string{"tier": {"smoke"}},
		}})
	case strings.HasSuffix(path, "/history"):
		f.writeJSON(w, map[string]any{"runId": "run-1", "status": f.status(), "events": []events.Record{{
			Type: "spec_end", Timestamp: "2026-12-15T10:30:00Z", Data: json.RawMessage(`{"name":"Login"}`),
		}}})
	case strings.HasSuffix(path, "/events"):
		if strings.Contains(path, "missing") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if f.eventHold {
			w.WriteHeader(http.StatusOK)
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			<-r.Context().Done()
			return
		}
		_, _ = io.WriteString(w, "data: {\"type\":\"step\",\"timestamp\":\"2026-12-15T10:30:00Z\",\"data\":{}}\n\n")
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
	case strings.Contains(path, "/report"):
		if r.URL.Query().Get("format") == "html" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, "<html><body>rendered report</body></html>")
			return
		}
		f.writeJSON(w, map[string]any{"id": "run-1"})
	case strings.HasPrefix(path, "/v1/runs/"):
		f.writeJSON(w, store.Run{
			ID: "run-1", Status: f.status(), SHA: "abcdef1234567",
			CreatedAt: fixtureTime, UpdatedAt: fixtureTime,
		})
	case path == "/v1/source/status":
		if f.sourceStatus == nil {
			http.NotFound(w, r)
			return
		}
		f.writeJSON(w, *f.sourceStatus)
	case path == "/v1/source/rebuild" && r.Method == http.MethodPost:
		status := f.rebuildStatus
		if status == 0 {
			status = http.StatusOK
		}
		w.WriteHeader(status)
		f.writeJSON(w, map[string]bool{"rebuilt": true})
	case path == "/v1/scenarios" && r.Method == http.MethodPost:
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "yaml") {
			f.t.Errorf("POST body missing yaml: %s", body)
		}
		status := f.scenarioStatus
		if status == 0 {
			status = http.StatusOK
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, f.scenarioBody)
	case path == "/v1/scenarios":
		name := "Login"
		if project := r.URL.Query().Get("project"); project != "" {
			name = "Login-" + project
		}
		f.writeJSON(w, []suite.Scenario{{Name: name, Service: "auth", Steps: []suite.Step{
			{Service: "auth", Endpoint: "login", Condition: "success"},
		}}})
	case strings.HasPrefix(path, "/v1/projects/") && strings.HasSuffix(path, "/refs"):
		f.writeJSON(w, workspace.Refs{Default: "main", Branches: []string{"main", "feat/x"}, Tags: []string{"v1"}})
	case path == "/v1/projects":
		f.writeJSON(w, []string{"alpha", "beta"})
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeAPI) writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func newTestApp(t *testing.T) (*fakeAPI, *httptest.Server) {
	t.Helper()
	api := &fakeAPI{t: t}
	server := httptest.NewServer(api)
	t.Cleanup(server.Close)
	return api, server
}

func getPage(t *testing.T, handler http.Handler, path string, auth string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func csrfFromPage(t *testing.T, handler http.Handler, path string) string {
	t.Helper()
	rec := getPage(t, handler, path, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d", path, rec.Code)
	}
	const marker = `name="csrf_token" value="`
	body := rec.Body.String()
	i := strings.Index(body, marker)
	if i < 0 {
		t.Fatalf("GET %s has no CSRF token field", path)
	}
	rest := body[i+len(marker):]
	j := strings.IndexByte(rest, '"')
	if j < 0 {
		t.Fatalf("GET %s has a malformed CSRF token field", path)
	}
	return rest[:j]
}

func postForm(t *testing.T, handler http.Handler, path string, form url.Values, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestSuitePagesFollowTheSelectedProject(t *testing.T) {
	api, server := newTestApp(t)
	app := New(server.URL)
	for _, path := range []string{"/", "/scenarios"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(&http.Cookie{Name: projectCookie, Value: "beta"})
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d %s", path, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "local suite model") {
			t.Errorf("GET %s still carries the old server-model notice", path)
		}
	}
	if api.journeyProject != "beta" {
		t.Errorf("journey requested project %q, want beta", api.journeyProject)
	}
	rec := getPageWithCookie(t, app, "/scenarios", projectCookie, "beta")
	if !strings.Contains(rec.Body.String(), "Login-beta") {
		t.Error("scenarios did not load the project's model")
	}
}

func getPageWithCookie(t *testing.T, handler http.Handler, path, name, value string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.AddCookie(&http.Cookie{Name: name, Value: value})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestConsoleDefaultsToFirstProject(t *testing.T) {
	api, server := newTestApp(t)
	rec := getPage(t, New(server.URL), "/", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("journey = %d", rec.Code)
	}
	if api.journeyProject != "alpha" {
		t.Errorf("journey requested project %q, want the first configured one", api.journeyProject)
	}
}

func TestRunsOfferProjectRefs(t *testing.T) {
	_, server := newTestApp(t)
	app := New(server.URL)
	req := httptest.NewRequest(http.MethodGet, "/runs", nil)
	req.AddCookie(&http.Cookie{Name: projectCookie, Value: "beta"})
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("runs = %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `name="ref"`) || !strings.Contains(body, `value="feat/x"`) {
		t.Errorf("ref filter is not the project's list")
	}
}

func TestProjectSelectorUsesCookie(t *testing.T) {
	api, server := newTestApp(t)
	app := New(server.URL)

	rec := getPage(t, app, "/runs?project=beta&status=passed", "")
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("selector = %d %s", rec.Code, rec.Body.String())
	}
	if loc := rec.Header().Get("Location"); loc != "/runs?status=passed" {
		t.Errorf("location = %q", loc)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != projectCookie || cookies[0].Value != "beta" {
		t.Fatalf("cookies = %v", cookies)
	}

	req := httptest.NewRequest(http.MethodGet, "/runs", nil)
	req.AddCookie(cookies[0])
	scoped := httptest.NewRecorder()
	app.ServeHTTP(scoped, req)
	if scoped.Code != http.StatusOK {
		t.Fatalf("scoped runs = %d %s", scoped.Code, scoped.Body.String())
	}
	if got := api.runsQuery.Get("project"); got != "beta" {
		t.Errorf("API project = %q, want beta", got)
	}
	body := scoped.Body.String()
	if !strings.Contains(body, `value="alpha"`) || !strings.Contains(body, `value="beta"`) {
		t.Error("project switcher is missing from the layout")
	}
}

func TestRunsForwardRefFilter(t *testing.T) {
	api, server := newTestApp(t)
	app := New(server.URL)

	rec := getPage(t, app, "/runs?ref=feat/PAY-42", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("runs = %d %s", rec.Code, rec.Body.String())
	}
	if got := api.runsQuery.Get("ref"); got != "feat/PAY-42" {
		t.Errorf("API ref = %q", got)
	}
	if !strings.Contains(rec.Body.String(), `value="feat/PAY-42"`) {
		t.Error("ref filter input does not keep its value")
	}
}

func TestPagesAreServerRenderedWithoutJS(t *testing.T) {
	_, api := newTestApp(t)
	app := New(api.URL)
	cases := []struct{ path, want string }{
		{"/", "Journey"},
		{"/runs", "run-1"},
		{"/runs/run-1", "Event timeline"},
		{"/trend", "Trend"},
		{"/flakes", "Flakes"},
		{"/scenarios", "Login"},
		{"/scenarios/author", "Author scenario"},
	}
	for _, tc := range cases {
		rec := getPage(t, app, tc.path, "")
		body := rec.Body.String()
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d: %s", tc.path, rec.Code, body)
			continue
		}
		if !strings.Contains(body, tc.want) {
			t.Errorf("GET %s missing %q", tc.path, tc.want)
		}
		withoutAllowed := strings.ReplaceAll(body, `<script src="/static/flow.js" defer></script>`, "")
		withoutAllowed = strings.ReplaceAll(withoutAllowed, `<script src="/static/live.js" defer></script>`, "")
		if strings.Contains(withoutAllowed, "<script") || strings.Contains(body, "onclick=") {
			t.Errorf("GET %s contains unexpected client-side code", tc.path)
		}
		if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "default-src 'none'") {
			t.Errorf("GET %s missing CSP", tc.path)
		}
	}
}

func TestHealthzDoesNotCallAPI(t *testing.T) {
	fake, api := newTestApp(t)
	fake.unauthorized = true
	rec := getPage(t, New(api.URL), "/healthz", "")
	if rec.Code != http.StatusOK || rec.Body.String() != "ok\n" {
		t.Fatalf("healthz = %d %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Error("healthz is missing security headers")
	}
}

func TestDashboardMarksActiveNav(t *testing.T) {
	_, api := newTestApp(t)
	rec := getPage(t, New(api.URL), "/runs", "")
	body := rec.Body.String()
	if !hasActiveLink(body, "/runs") {
		t.Errorf("runs nav is not marked active: %s", body)
	}
	if strings.Count(body, `aria-current="page"`) != 1 {
		t.Errorf("expected exactly one active nav link: %s", body)
	}
}

func hasActiveLink(body, href string) bool {
	i := strings.Index(body, `<a href="`+href+`"`)
	if i < 0 {
		return false
	}
	end := strings.Index(body[i:], ">")
	return end >= 0 && strings.Contains(body[i:i+end+1], `aria-current="page"`)
}

func TestAuthorizationIsForwarded(t *testing.T) {
	fake, api := newTestApp(t)
	getPage(t, New(api.URL), "/runs", "Basic dXNlcjpwYXNz")
	if fake.auth != "Basic dXNlcjpwYXNz" {
		t.Errorf("forwarded auth = %q", fake.auth)
	}
}

func TestUnauthorizedIsRelayed(t *testing.T) {
	fake, api := newTestApp(t)
	fake.unauthorized = true
	rec := getPage(t, New(api.URL), "/runs", "")
	if rec.Code != http.StatusUnauthorized ||
		!strings.Contains(rec.Header().Get("WWW-Authenticate"), "Basic") {
		t.Errorf("401 relay = %d %v", rec.Code, rec.Header())
	}
}

func TestAuthorSubmitRedirectsAndRerendersFindings(t *testing.T) {
	fake, api := newTestApp(t)
	app := New(api.URL)
	token := csrfFromPage(t, app, "/scenarios/author")

	form := url.Values{"file": {"smoke.yml"}, "yaml": {"name: smoke\n"}, "csrf_token": {token}}
	rec := postForm(t, app, "/scenarios/author", form, nil)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/scenarios?written=smoke.yml" {
		t.Errorf("redirect = %d %q", rec.Code, rec.Header().Get("Location"))
	}

	fake.scenarioStatus = http.StatusConflict
	fake.scenarioBody = `{"findings":[{"code":"E001","severity":"error","message":"unknown keyword"}],"errors":1,"warnings":0}`
	rec = postForm(t, app, "/scenarios/author", form, nil)
	body := rec.Body.String()
	if rec.Code != http.StatusConflict || !strings.Contains(body, "E001") || !strings.Contains(body, "smoke.yml") {
		t.Errorf("conflict page = %d %s", rec.Code, body)
	}
	if !strings.Contains(body, `value="`+token+`"`) {
		t.Error("conflict page must re-render the CSRF token")
	}
}

func TestAuthorSubmitRequiresCSRF(t *testing.T) {
	_, api := newTestApp(t)
	app := New(api.URL)
	token := csrfFromPage(t, app, "/scenarios/author")
	base := url.Values{"file": {"smoke.yml"}, "yaml": {"name: smoke\n"}}
	for name, token := range map[string]string{
		"missing": "",
		"wrong":   token + "x",
	} {
		form := url.Values{"file": base["file"], "yaml": base["yaml"]}
		if token != "" {
			form.Set("csrf_token", token)
		}
		rec := postForm(t, app, "/scenarios/author", form, nil)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s CSRF token = %d %s", name, rec.Code, rec.Body.String())
		}
	}
}

func TestCrossOriginAuthorSubmitIsRejected(t *testing.T) {
	_, api := newTestApp(t)
	app := New(api.URL)
	token := csrfFromPage(t, app, "/scenarios/author")
	form := url.Values{"file": {"smoke.yml"}, "yaml": {"name: smoke\n"}, "csrf_token": {token}}
	cases := []struct{ name, header, value string }{
		{"origin", "Origin", "https://evil.example"},
		{"referer", "Referer", "https://evil.example/page"},
		{"fetch-site", "Sec-Fetch-Site", "cross-site"},
	}
	for _, tc := range cases {
		rec := postForm(t, app, "/scenarios/author", form, map[string]string{tc.header: tc.value})
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: POST = %d", tc.name, rec.Code)
		}
	}
}

func TestAuthorSubmitRelays401(t *testing.T) {
	fake, api := newTestApp(t)
	fake.unauthorized = true
	app := New(api.URL)
	token := csrfFromPage(t, app, "/scenarios/author")
	form := url.Values{"file": {"smoke.yml"}, "yaml": {"name: smoke\n"}, "csrf_token": {token}}
	rec := postForm(t, app, "/scenarios/author", form, nil)
	if rec.Code != http.StatusUnauthorized ||
		!strings.Contains(rec.Header().Get("WWW-Authenticate"), "Basic") {
		t.Errorf("401 relay = %d %v", rec.Code, rec.Header())
	}
}

func TestUnknownRouteIs404(t *testing.T) {
	_, api := newTestApp(t)
	rec := getPage(t, New(api.URL), "/does-not-exist", "")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "page not found") {
		t.Errorf("unknown route = %d %s", rec.Code, rec.Body.String())
	}
}

func TestJourneyCoverageGapView(t *testing.T) {
	_, api := newTestApp(t)
	rec := getPage(t, New(api.URL), "/", "")
	body := rec.Body.String()
	for _, want := range []string{
		"Coverage gap", "Uncovered", "Suite model only", "flow-map",
		"/login", "success", "unused-condition", "flow-viewport", "data-flow-zoom",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("journey view missing %q", want)
		}
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("journey = %d %s", rec.Code, body)
	}
}

func TestDashboardLabelFilter(t *testing.T) {
	_, api := newTestApp(t)
	app := New(api.URL)
	rec := getPage(t, app, "/", "")
	if !strings.Contains(rec.Body.String(), `name="tier"`) ||
		!strings.Contains(rec.Body.String(), `value="smoke"`) {
		t.Errorf("label dropdown missing: %s", rec.Body.String())
	}
	rec = getPage(t, app, "/?tier=smoke", "")
	if !strings.Contains(rec.Body.String(), `>/login</text>`) ||
		!strings.Contains(rec.Body.String(), `value="smoke" selected`) {
		t.Errorf("matching label should keep the scenario: %s", rec.Body.String())
	}
	rec = getPage(t, app, "/?tier=other", "")
	if strings.Contains(rec.Body.String(), `>/login</text>`) ||
		!strings.Contains(rec.Body.String(), "No flows match this filter") {
		t.Errorf("non-matching label should hide the scenario: %s", rec.Body.String())
	}
}

func TestJourneyNodeIsClickable(t *testing.T) {
	_, api := newTestApp(t)
	app := New(api.URL)
	rec := getPage(t, app, "/", "")
	if !strings.Contains(rec.Body.String(), `href="/?node=n1"`) {
		t.Errorf("node pill is not clickable: %s", rec.Body.String())
	}
	rec = getPage(t, app, "/?node=n1", "")
	body := rec.Body.String()
	for _, want := range []string{"node-detail", "auth/login", "used by 1 flow"} {
		if !strings.Contains(body, want) {
			t.Errorf("node detail missing %q", want)
		}
	}
}

func TestDevSourcePanelAndRebuild(t *testing.T) {
	fake, api := newTestApp(t)
	app := New(api.URL)
	rec := getPage(t, app, "/", "")
	if strings.Contains(rec.Body.String(), "Dev source") {
		t.Error("source panel must be hidden when dev mode is off")
	}
	fake.sourceStatus = &SourceStatus{
		Head: "abc1234", Key: "k1", Dirty: true,
	}
	rec = getPage(t, app, "/", "")
	if !strings.Contains(rec.Body.String(), "Dev source") ||
		!strings.Contains(rec.Body.String(), "abc1234") {
		t.Errorf("source panel missing: %s", rec.Body.String())
	}
	token := csrfFromPage(t, app, "/")

	form := url.Values{"csrf_token": {token}}
	res := postForm(t, app, "/source/rebuild", form, nil)
	if res.Code != http.StatusSeeOther || res.Header().Get("Location") != "/" {
		t.Errorf("rebuild redirect = %d %q", res.Code, res.Header().Get("Location"))
	}

	res = postForm(t, app, "/source/rebuild", url.Values{}, nil)
	if res.Code != http.StatusForbidden {
		t.Errorf("rebuild without CSRF token = %d", res.Code)
	}
	res = postForm(t, app, "/source/rebuild", url.Values{"csrf_token": {"wrong"}}, nil)
	if res.Code != http.StatusForbidden {
		t.Errorf("rebuild with wrong CSRF token = %d", res.Code)
	}
	res = postForm(t, app, "/source/rebuild", form, map[string]string{"Origin": "https://evil.example"})
	if res.Code != http.StatusForbidden {
		t.Errorf("cross-origin rebuild = %d", res.Code)
	}
}

func TestSavedScenarioNotice(t *testing.T) {
	_, api := newTestApp(t)
	rec := getPage(t, New(api.URL), "/scenarios?written=smoke.yml", "")
	if !strings.Contains(rec.Body.String(), "Saved smoke.yml") {
		t.Errorf("saved notice missing: %s", rec.Body.String())
	}
}

func TestReportIsProxiedUnwrapped(t *testing.T) {
	_, api := newTestApp(t)
	rec := getPage(t, New(api.URL), "/runs/run-1/report?format=html", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "rendered report") {
		t.Errorf("report = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "<nav") {
		t.Error("report must not be wrapped in the app layout")
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Errorf("content type = %q", rec.Header().Get("Content-Type"))
	}
}

func TestUnknownReportFormatIsRejected(t *testing.T) {
	_, api := newTestApp(t)
	rec := getPage(t, New(api.URL), "/runs/run-1/report?format=exe", "")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "unknown report format") {
		t.Errorf("bad format = %d %s", rec.Code, rec.Body.String())
	}
}

func TestUnreachableAPIReturns502(t *testing.T) {
	rec := getPage(t, New("http://127.0.0.1:1"), "/runs", "")
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "unreachable") {
		t.Errorf("down API = %d %s", rec.Code, rec.Body.String())
	}
}

func TestLiveScriptIsServed(t *testing.T) {
	_, api := newTestApp(t)
	rec := getPage(t, New(api.URL), "/static/live.js", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") {
		t.Errorf("live.js = %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	if !strings.Contains(rec.Body.String(), "EventSource") {
		t.Error("live.js must open the event stream")
	}
}

func TestRunningRunPageEnablesLiveEvents(t *testing.T) {
	fake, api := newTestApp(t)
	fake.runStatus = "running"
	rec := getPage(t, New(api.URL), "/runs/run-1", "")
	body := rec.Body.String()
	for _, want := range []string{
		`<script src="/static/live.js"`, `data-live="true"`,
		`data-events-url="/runs/run-1/events"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("running page missing %q", want)
		}
	}
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self'") || !strings.Contains(csp, "connect-src 'self'") {
		t.Errorf("CSP = %q", csp)
	}
	if strings.Contains(body, "onclick=") {
		t.Error("no inline handlers are allowed")
	}
}

func TestTerminalRunPageHasNoScript(t *testing.T) {
	_, api := newTestApp(t)
	rec := getPage(t, New(api.URL), "/runs/run-1", "")
	if strings.Contains(rec.Body.String(), "<script") {
		t.Error("terminal run must not load live script")
	}
}

func TestEventsStreamIsProxiedWithAuth(t *testing.T) {
	fake, api := newTestApp(t)
	fake.runStatus = "running"
	rec := getPage(t, New(api.URL), "/runs/run-1/events", "Basic dXNlcjpwYXNz")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `data: {"type":"step"`) {
		t.Errorf("events = %d %q", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "text/event-stream") {
		t.Errorf("content type = %q", rec.Header().Get("Content-Type"))
	}
	if fake.auth != "Basic dXNlcjpwYXNz" {
		t.Errorf("forwarded auth = %q", fake.auth)
	}
}

func TestEventsStreamErrors(t *testing.T) {
	fake, api := newTestApp(t)
	rec := getPage(t, New(api.URL), "/runs/missing/events", "")
	if rec.Code != http.StatusNotFound {
		t.Errorf("missing run events = %d %s", rec.Code, rec.Body.String())
	}
	fake.unauthorized = true
	rec = getPage(t, New(api.URL), "/runs/run-1/events", "")
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Header().Get("WWW-Authenticate"), "Basic") {
		t.Errorf("401 events = %d %v", rec.Code, rec.Header())
	}
}

func TestFlowScriptIsServed(t *testing.T) {
	_, api := newTestApp(t)
	rec := getPage(t, New(api.URL), "/static/flow.js", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") {
		t.Errorf("flow.js = %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	if !strings.Contains(rec.Body.String(), "addEventListener") {
		t.Error("flow.js must wire canvas controls")
	}
}

func TestCSSIsServed(t *testing.T) {
	_, api := newTestApp(t)
	rec := getPage(t, New(api.URL), "/static/app.css", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "text/css") {
		t.Errorf("css = %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	if strings.Contains(rec.Body.String(), "<script") {
		t.Error("css must not contain scripts")
	}
}
