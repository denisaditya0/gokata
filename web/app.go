// Package webui renders gokata's REST API as server-rendered pages. It holds
// no store and reads every view over HTTP.
package webui

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/a-h/templ"
	"github.com/denisaditya0/gokata/lint"
	views "github.com/denisaditya0/gokata/web/templ"
)

//go:embed static/app.css static/live.js static/flow.js
var staticFiles embed.FS

// script-src/connect-src cover the run page's external live.js and same-origin
// SSE proxy; no inline scripts are allowed.
const contentSecurityPolicy = "default-src 'none'; style-src 'self'; script-src 'self'; connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"

// App is the stateless web console: every page is built from REST responses.
type App struct {
	client *Client
	mux    *http.ServeMux
	csrf   string
	sse    sseGate

	projectsMu sync.Mutex
	projects   []string
	projectsAt time.Time
}

// projectCookie keeps the console's selected project between pages; the API
// stays stateless.
const projectCookie = "gokata_project"

func New(apiBase string) http.Handler { return newApp(apiBase) }

func newApp(apiBase string) *App {
	a := &App{client: NewClient(apiBase), csrf: rand.Text()}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.healthz)
	mux.HandleFunc("GET /{$}", a.journey)
	mux.HandleFunc("GET /runs", a.runs)
	mux.HandleFunc("GET /runs/{id}", a.run)
	mux.HandleFunc("GET /runs/{id}/events", a.runEvents)
	mux.HandleFunc("GET /runs/{id}/report", a.report)
	mux.HandleFunc("GET /trend", a.trend)
	mux.HandleFunc("GET /flakes", a.flakes)
	mux.HandleFunc("GET /scenarios", a.scenarios)
	mux.HandleFunc("POST /source/rebuild", a.rebuildSource)
	mux.HandleFunc("GET /scenarios/author", a.authorForm)
	mux.HandleFunc("POST /scenarios/author", a.authorSubmit)
	mux.Handle("GET /static/app.css", http.FileServer(http.FS(staticFiles)))
	mux.Handle("GET /static/live.js", http.FileServer(http.FS(staticFiles)))
	mux.Handle("GET /static/flow.js", http.FileServer(http.FS(staticFiles)))
	mux.HandleFunc("/", a.notFound)
	a.mux = mux
	return a
}

func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	if a.selectProject(w, r) {
		return
	}
	a.mux.ServeHTTP(w, r)
}

// selectProject turns ?project= into a cookie and redirects to the same page
// without the parameter, so page links never carry the selection.
func (a *App) selectProject(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	q := r.URL.Query()
	if !q.Has("project") {
		return false
	}
	name := strings.TrimSpace(q.Get("project"))
	if len(name) > 64 {
		name = ""
	}
	q.Del("project")
	target := r.URL.Path
	if encoded := q.Encode(); encoded != "" {
		target += "?" + encoded
	}
	http.SetCookie(w, &http.Cookie{
		Name: projectCookie, Value: name, Path: "/", MaxAge: 30 * 24 * 60 * 60,
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, target, http.StatusSeeOther)
	return true
}

func currentProject(r *http.Request) string {
	if cookie, err := r.Cookie(projectCookie); err == nil {
		return cookie.Value
	}
	return ""
}

// projectList caches the API's project names briefly: every page renders the
// switcher, but not a round trip for it.
func (a *App) projectList(ctx context.Context) []string {
	a.projectsMu.Lock()
	if time.Since(a.projectsAt) < 10*time.Second {
		names := a.projects
		a.projectsMu.Unlock()
		return names
	}
	a.projectsMu.Unlock()

	names, err := a.client.Projects(ctx)
	a.projectsMu.Lock()
	defer a.projectsMu.Unlock()
	a.projectsAt = time.Now()
	if err == nil {
		a.projects = names
	}
	return a.projects
}

func (a *App) validCSRF(token string) bool {
	return subtle.ConstantTimeCompare([]byte(token), []byte(a.csrf)) == 1
}

func (a *App) notFound(w http.ResponseWriter, r *http.Request) {
	a.renderPage(w, r, http.StatusNotFound, "Not found",
		views.ErrorPage(http.StatusNotFound, "page not found"))
}

func (a *App) healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok\n"))
}

func activeNav(title string) string {
	switch {
	case title == "Journey":
		return "journey"
	case title == "Runs" || strings.HasPrefix(title, "Run "):
		return "runs"
	case title == "Trend":
		return "trend"
	case title == "Flakes":
		return "flakes"
	case title == "Scenarios" || title == "Author scenario":
		return "scenarios"
	default:
		return ""
	}
}

// effectiveProject is the project the console shows: the cookie, else the
// first configured project, so suite pages never fall back to an empty local
// model while projects exist.
func (a *App) effectiveProject(ctx context.Context, r *http.Request) string {
	if project := currentProject(r); project != "" {
		return project
	}
	projects := a.projectList(ctx)
	if len(projects) > 0 {
		return projects[0]
	}
	return ""
}

func (a *App) renderPage(w http.ResponseWriter, r *http.Request, status int, title string, content templ.Component) {
	var body bytes.Buffer
	chrome := views.Layout(title, activeNav(title), a.projectList(authCtx(r)), a.effectiveProject(authCtx(r), r), content)
	if err := chrome.Render(r.Context(), &body); err != nil {
		http.Error(w, "gokata-web: render failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Add("Vary", "Authorization")
	w.WriteHeader(status)
	_, _ = w.Write(body.Bytes())
}

// apiFailure reports an API error as a page and returns true when handled.
func (a *App) apiFailure(w http.ResponseWriter, r *http.Request, err error) bool {
	if err == nil {
		return false
	}
	var apiErr *apiError
	if errors.As(err, &apiErr) {
		// Log status and page path only: an upstream body may contain details
		// that must not reach this process's logs.
		fmt.Fprintf(os.Stderr, "gokata-web: API %d for %s\n", apiErr.Status, r.URL.Path)
		switch {
		case apiErr.Status == http.StatusUnauthorized:
			if apiErr.WWWAuthenticate != "" {
				w.Header().Set("WWW-Authenticate", apiErr.WWWAuthenticate)
			}
			a.renderPage(w, r, http.StatusUnauthorized, "Unauthorized",
				views.ErrorPage(http.StatusUnauthorized, "The API requires credentials."))
			return true
		case apiErr.Status == http.StatusNotFound:
			a.renderPage(w, r, http.StatusNotFound, "Not found",
				views.ErrorPage(http.StatusNotFound, apiErr.Body))
			return true
		case apiErr.Status >= 400 && apiErr.Status < 500:
			a.renderPage(w, r, apiErr.Status, "Request error",
				views.ErrorPage(apiErr.Status, apiErr.Body))
			return true
		}
	}
	fmt.Fprintf(os.Stderr, "gokata-web: API request for %s failed: %T\n", r.URL.Path, err)
	a.renderPage(w, r, http.StatusBadGateway, "API unreachable",
		views.ErrorPage(http.StatusBadGateway, "Gokata API is unreachable. Check --api and that gokata serve is running."))
	return true
}

func authCtx(r *http.Request) context.Context {
	return WithAuth(r.Context(), r.Header.Get("Authorization"))
}

func (a *App) journey(w http.ResponseWriter, r *http.Request) {
	project := a.effectiveProject(authCtx(r), r)
	journey, err := a.client.Journey(authCtx(r), project)
	if a.apiFailure(w, r, err) {
		return
	}
	coverage, err := a.client.Coverage(authCtx(r), project)
	if a.apiFailure(w, r, err) {
		return
	}
	q := r.URL.Query()
	filters := map[string]string{}
	for key, values := range q {
		if key == "service" || key == "q" || key == "node" || len(values) == 0 || values[0] == "" {
			continue
		}
		if len(filters) < 16 {
			filters[key] = values[0]
		}
	}
	head := ""
	dirty := false
	// Dev status is optional: any error just hides the panel.
	if source, err := a.client.SourceStatus(authCtx(r)); err == nil {
		head, dirty = source.Head, source.Dirty
	}
	a.renderPage(w, r, http.StatusOK, "Journey",
		views.JourneyPage(journey, coverage, q.Get("service"), filters, strings.TrimSpace(q.Get("q")), q.Get("node"), head, dirty, a.csrf))
}

func (a *App) rebuildSource(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		a.renderPage(w, r, http.StatusForbidden, "Forbidden",
			views.ErrorPage(http.StatusForbidden, "cross-origin writes are not allowed"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		a.renderPage(w, r, http.StatusBadRequest, "Bad request",
			views.ErrorPage(http.StatusBadRequest, "submitted form is invalid or too large"))
		return
	}
	if !a.validCSRF(r.FormValue("csrf_token")) {
		a.renderPage(w, r, http.StatusForbidden, "Forbidden",
			views.ErrorPage(http.StatusForbidden, "invalid or missing CSRF token"))
		return
	}
	status, _, challenge, err := a.client.Rebuild(authCtx(r))
	if status == http.StatusUnauthorized {
		if challenge != "" {
			w.Header().Set("WWW-Authenticate", challenge)
		}
		a.renderPage(w, r, http.StatusUnauthorized, "Unauthorized",
			views.ErrorPage(http.StatusUnauthorized, "The API requires credentials."))
		return
	}
	if err != nil || status >= 500 {
		if err != nil {
			fmt.Fprintf(os.Stderr, "gokata-web: rebuild failed: %T\n", err)
		}
		a.renderPage(w, r, http.StatusBadGateway, "API unreachable",
			views.ErrorPage(http.StatusBadGateway, "Gokata API is unreachable. Check --api and that gokata serve is running."))
		return
	}
	if status != http.StatusOK && status != http.StatusCreated {
		a.renderPage(w, r, status, "Rebuild failed",
			views.ErrorPage(status, "rebuild rejected by the API"))
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *App) runs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	status, label := q.Get("status"), q.Get("label")
	ref := strings.TrimSpace(q.Get("ref"))
	limit, offset := boundedInt(q.Get("limit"), 25, 1, 200), boundedInt(q.Get("offset"), 0, 0, 1<<30)
	params := url.Values{}
	if status != "" {
		params.Set("status", status)
	}
	if label != "" {
		params.Set("label", label)
	}
	if ref != "" {
		params.Set("ref", ref)
	}
	if project := a.effectiveProject(authCtx(r), r); project != "" {
		params.Set("project", project)
	}
	params.Set("limit", strconv.Itoa(limit))
	params.Set("offset", strconv.Itoa(offset))
	runs, total, err := a.client.Runs(authCtx(r), params.Encode())
	if a.apiFailure(w, r, err) {
		return
	}
	a.renderPage(w, r, http.StatusOK, "Runs", views.RunsPage(runs, total, limit, offset, status, label, ref, a.refOptions(authCtx(r), a.effectiveProject(authCtx(r), r), ref)))
}

// refOptions lists a project's branches and tags for the console filter, and
// keeps a temporarily missing value selectable. Errors hide the list.
func (a *App) refOptions(ctx context.Context, project, selected string) []string {
	if project == "" {
		return nil
	}
	refs, err := a.client.Refs(ctx, project)
	if err != nil {
		return nil
	}
	options := make([]string, 0, len(refs.Branches)+len(refs.Tags)+1)
	seen := map[string]bool{}
	add := func(name string) {
		if name != "" && !seen[name] {
			seen[name] = true
			options = append(options, name)
		}
	}
	if selected != "" {
		add(selected)
	}
	for _, name := range refs.Branches {
		add(name)
	}
	for _, name := range refs.Tags {
		add(name)
	}
	return options
}

func (a *App) run(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ctx := authCtx(r)
	run, err := a.client.Run(ctx, id)
	if a.apiFailure(w, r, err) {
		return
	}
	history, err := a.client.History(ctx, id)
	if a.apiFailure(w, r, err) {
		return
	}
	a.renderPage(w, r, http.StatusOK, "Run "+run.ID, views.RunPage(run, history))
}

// runEvents proxies the API's SSE stream so the browser uses same-origin
// EventSource and the web process keeps forwarding only the request's auth.
func (a *App) runEvents(w http.ResponseWriter, r *http.Request) {
	if !a.sse.acquire() {
		w.Header().Set("Retry-After", "1")
		http.Error(w, "too many event subscribers", http.StatusServiceUnavailable)
		return
	}
	defer a.sse.release()

	idleFor := a.sse.idleTimeout()
	ctx, cancel := context.WithCancel(authCtx(r))
	defer cancel()
	activity := make(chan struct{}, 1)
	done := make(chan struct{})
	defer close(done)
	go func() {
		timer := time.NewTimer(idleFor)
		defer timer.Stop()
		for {
			select {
			case <-done:
				return
			case <-activity:
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(idleFor)
			case <-timer.C:
				cancel()
				return
			}
		}
	}()

	resp, err := a.client.OpenEvents(ctx, r.PathValue("id"))
	if err != nil {
		if ctx.Err() != nil && r.Context().Err() == nil {
			http.Error(w, "event stream idle", http.StatusGatewayTimeout)
			return
		}
		var apiErr *apiError
		if errors.As(err, &apiErr) {
			switch apiErr.Status {
			case http.StatusUnauthorized:
				if apiErr.WWWAuthenticate != "" {
					w.Header().Set("WWW-Authenticate", apiErr.WWWAuthenticate)
				}
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			case http.StatusNotFound:
				http.Error(w, "run not found", http.StatusNotFound)
				return
			default:
				if apiErr.Status >= 400 && apiErr.Status < 500 {
					http.Error(w, "events rejected", apiErr.Status)
					return
				}
			}
		}
		fmt.Fprintf(os.Stderr, "gokata-web: events for %s failed: %T\n", r.URL.Path, err)
		http.Error(w, "Gokata API is unreachable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Add("Vary", "Authorization")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	notify := func() {
		select {
		case activity <- struct{}{}:
		default:
		}
	}
	reader := bufio.NewReader(resp.Body)
	buf := make([]byte, 32*1024)
	for {
		n, readErr := reader.Read(buf)
		if n > 0 {
			notify()
			if _, err := w.Write(buf[:n]); err != nil {
				return
			}
			flusher.Flush()
		}
		if readErr != nil {
			return
		}
	}
}

func (a *App) report(w http.ResponseWriter, r *http.Request) {
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "html"
	}
	switch format {
	case "html", "json", "junit", "markdown":
	default:
		a.renderPage(w, r, http.StatusBadRequest, "Bad format",
			views.ErrorPage(http.StatusBadRequest, "unknown report format: "+format))
		return
	}
	body, _, err := a.client.Report(authCtx(r), r.PathValue("id"), format)
	if a.apiFailure(w, r, err) {
		return
	}
	// Content type comes from the allowlisted format, not the upstream header.
	contentTypes := map[string]string{
		"html": "text/html; charset=utf-8", "json": "application/json",
		"junit": "application/xml", "markdown": "text/markdown; charset=utf-8",
	}
	w.Header().Set("Content-Type", contentTypes[format])
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Add("Vary", "Authorization")
	if format == "html" {
		// Default report templates use inline styles; nothing else is needed.
		w.Header().Set("Content-Security-Policy",
			"default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (a *App) trend(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	window, buckets := boundedInt(q.Get("window"), 20, 1, 1000), boundedInt(q.Get("buckets"), 10, 1, 50)
	if buckets > window {
		buckets = window
	}
	label := q.Get("label")
	ref := strings.TrimSpace(q.Get("ref"))
	params := url.Values{}
	params.Set("window", strconv.Itoa(window))
	params.Set("buckets", strconv.Itoa(buckets))
	if label != "" {
		params.Set("label", label)
	}
	if ref != "" {
		params.Set("ref", ref)
	}
	if project := a.effectiveProject(authCtx(r), r); project != "" {
		params.Set("project", project)
	}
	bucketsData, err := a.client.Trend(authCtx(r), params.Encode())
	if a.apiFailure(w, r, err) {
		return
	}
	a.renderPage(w, r, http.StatusOK, "Trend", views.TrendPage(bucketsData, window, buckets, label, ref))
}

func (a *App) flakes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	window, minRuns := boundedInt(q.Get("window"), 20, 1, 1000), boundedInt(q.Get("minRuns"), 3, 2, 1000)
	label := q.Get("label")
	ref := strings.TrimSpace(q.Get("ref"))
	params := url.Values{}
	params.Set("window", strconv.Itoa(window))
	params.Set("minRuns", strconv.Itoa(minRuns))
	if label != "" {
		params.Set("label", label)
	}
	if ref != "" {
		params.Set("ref", ref)
	}
	if project := a.effectiveProject(authCtx(r), r); project != "" {
		params.Set("project", project)
	}
	flakes, err := a.client.Flakes(authCtx(r), params.Encode())
	if a.apiFailure(w, r, err) {
		return
	}
	a.renderPage(w, r, http.StatusOK, "Flakes", views.FlakesPage(flakes, window, minRuns, label, ref))
}

func (a *App) scenarios(w http.ResponseWriter, r *http.Request) {
	scenarios, err := a.client.Scenarios(authCtx(r), a.effectiveProject(authCtx(r), r))
	if a.apiFailure(w, r, err) {
		return
	}
	a.renderPage(w, r, http.StatusOK, "Scenarios",
		views.ScenariosPage(scenarios, r.URL.Query().Get("written")))
}

func (a *App) authorForm(w http.ResponseWriter, r *http.Request) {
	a.renderPage(w, r, http.StatusOK, "Author scenario", views.AuthorPage("", "", "", nil, a.csrf))
}

func (a *App) authorSubmit(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		a.renderPage(w, r, http.StatusForbidden, "Forbidden",
			views.ErrorPage(http.StatusForbidden, "cross-origin writes are not allowed"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		a.renderPage(w, r, http.StatusBadRequest, "Author scenario",
			views.AuthorPage("", "", "submitted form is invalid or too large", nil, a.csrf))
		return
	}
	if !a.validCSRF(r.FormValue("csrf_token")) {
		a.renderPage(w, r, http.StatusForbidden, "Forbidden",
			views.ErrorPage(http.StatusForbidden, "invalid or missing CSRF token"))
		return
	}
	file, yamlText := r.FormValue("file"), r.FormValue("yaml")
	status, body, challenge, err := a.client.WriteScenario(authCtx(r), file, yamlText)
	if err != nil || status >= 500 {
		if err != nil {
			fmt.Fprintf(os.Stderr, "gokata-web: write scenario for %s failed: %T\n", r.URL.Path, err)
		}
		a.renderPage(w, r, http.StatusBadGateway, "API unreachable",
			views.ErrorPage(http.StatusBadGateway, "Gokata API is unreachable. Check --api and that gokata serve is running."))
		return
	}
	if status == http.StatusUnauthorized {
		if challenge != "" {
			w.Header().Set("WWW-Authenticate", challenge)
		}
		a.renderPage(w, r, http.StatusUnauthorized, "Unauthorized",
			views.ErrorPage(http.StatusUnauthorized, "The API requires credentials."))
		return
	}
	if status == http.StatusOK || status == http.StatusCreated {
		http.Redirect(w, r, "/scenarios?written="+url.QueryEscape(file), http.StatusSeeOther)
		return
	}
	message := body
	var findings []lint.Finding
	if status == http.StatusConflict {
		var report lint.Report
		if json.Unmarshal([]byte(body), &report) == nil {
			findings = report.Findings
			message = fmt.Sprintf("lint found %d error(s)", report.Errors)
		}
	}
	a.renderPage(w, r, status, "Author scenario", views.AuthorPage(file, yamlText, message, findings, a.csrf))
}

// sameOrigin rejects cross-site browser writes. Non-browser clients (no
// Origin/Referer/Fetch-Site) are allowed; console POST handlers also require
// their CSRF token.
func sameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin" || site == "none"
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		origin = r.Header.Get("Referer")
	}
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host != r.Host {
		return false
	}
	return parsed.Scheme == "http" || parsed.Scheme == "https"
}

func boundedInt(value string, fallback, min, max int) int {
	number, err := strconv.Atoi(value)
	if err != nil || number < min {
		return fallback
	}
	if number > max {
		return max
	}
	return number
}
