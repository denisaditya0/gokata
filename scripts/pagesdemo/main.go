// Command pagesdemo renders the gokata console as static HTML for GitHub Pages.
// It seeds a fixed run store, starts serve and gokata-web on loopback, captures
// the pages and rewrites absolute links so the snapshot works under a subpath.
//
// The output is deterministic: every seeded run and event uses a fixed date,
// so CI can regenerate it and fail on a diff.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/denisaditya0/gokata/store"
)

const (
	suiteName = "Storefront"
	baseTime  = "2026-12-15T10:30:00Z"
)

func main() {
	out := flag.String("out", "docs/demo", "output directory for the static snapshot")
	flag.Parse()
	if err := run(*out); err != nil {
		fmt.Fprintf(os.Stderr, "pagesdemo: %v\n", err)
		os.Exit(1)
	}
}

func run(outDir string) error {
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "gokata-pages-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	exe := ""
	if runtime.GOOS == "windows" {
		exe = ".exe"
	}
	gokata := filepath.Join(tmp, "gokata"+exe)
	webBin := filepath.Join(tmp, "gokata-web"+exe)
	if err := build(gokata, "./cmd/gokata"); err != nil {
		return err
	}
	if err := build(webBin, "./cmd/gokata-web"); err != nil {
		return err
	}

	reports := filepath.Join(tmp, "reports")
	runs, err := seed(reports)
	if err != nil {
		return err
	}
	dummy := filepath.Join(tmp, "suite.bin")
	if err := os.WriteFile(dummy, []byte("stub"), 0644); err != nil {
		return err
	}

	apiPort, err := freePort()
	if err != nil {
		return err
	}
	webPort, err := freePort()
	if err != nil {
		return err
	}
	apiAddr := "127.0.0.1:" + apiPort
	webAddr := "127.0.0.1:" + webPort

	api := exec.Command(gokata, "serve",
		"--addr", apiAddr,
		"--scenarios", filepath.Join(root, "testdata", "complex-suite", "scenarios"),
		"--steps", filepath.Join(root, "testdata", "complex-suite", "tests", "steps"),
		"--store", reports,
		"--binary", dummy,
	)
	api.Dir = root
	if err := api.Start(); err != nil {
		return err
	}
	defer api.Process.Kill()

	web := exec.Command(webBin, "--addr", webAddr, "--api", "http://"+apiAddr)
	web.Dir = root
	if err := web.Start(); err != nil {
		return err
	}
	defer web.Process.Kill()

	if err := waitHealthy("http://" + apiAddr + "/healthz"); err != nil {
		return fmt.Errorf("serve did not start: %w", err)
	}
	if err := waitHealthy("http://" + webAddr + "/healthz"); err != nil {
		return fmt.Errorf("gokata-web did not start: %w", err)
	}

	links := map[string]string{
		"/":                                "index.html",
		"/runs":                            "runs.html",
		"/trend":                           "trend.html",
		"/flakes":                          "flakes.html",
		"/scenarios":                       "scenarios.html",
		"/scenarios/author":                "scenarios.html",
		"/runs/" + runs.passed:             "run.html",
		"/runs/" + runs.failed:             "run-failed.html",
		"/runs/" + runs.passed + "/report": "report.html",
		"/runs/" + runs.failed + "/report": "report-failed.html",
	}
	pages := []struct{ path, file string }{
		{"/", "index.html"},
		{"/runs", "runs.html"},
		{"/runs/" + runs.passed, "run.html"},
		{"/runs/" + runs.failed, "run-failed.html"},
		{"/runs/" + runs.passed + "/report?format=html", "report.html"},
		{"/runs/" + runs.failed + "/report?format=html", "report-failed.html"},
		{"/trend", "trend.html"},
		{"/flakes", "flakes.html"},
		{"/scenarios", "scenarios.html"},
	}

	if err := os.MkdirAll(outDir, 0755); err != nil {
		return err
	}
	css, err := os.ReadFile(filepath.Join(root, "web", "static", "app.css"))
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(outDir, "app.css"), css, 0644); err != nil {
		return err
	}
	for _, page := range pages {
		body, err := fetch("http://" + webAddr + page.path)
		if err != nil {
			return fmt.Errorf("fetch %s: %w", page.path, err)
		}
		rendered := rewrite(body, links)
		if err := os.WriteFile(filepath.Join(outDir, page.file), []byte(rendered), 0644); err != nil {
			return err
		}
	}
	fmt.Printf("wrote %d console snapshots to %s\n", len(pages), outDir)
	return nil
}

type seeded struct{ passed, failed string }

// seed writes a fixed set of runs and artifacts. Dates never change so the
// snapshot is reproducible.
func seed(reports string) (seeded, error) {
	st, err := store.NewFS(reports)
	if err != nil {
		return seeded{}, err
	}
	ctx := context.Background()
	base, err := time.Parse(time.RFC3339, baseTime)
	if err != nil {
		return seeded{}, err
	}
	ids := seeded{passed: "run-20261215a", failed: "run-20261215b"}
	runs := []store.Run{
		{ID: ids.passed, Ref: "main", SHA: strings.Repeat("a1", 20), Status: "passed",
			Labels: map[string][]string{"tier": {"smoke"}, "stage": {"sit"}}, CreatedAt: base, UpdatedAt: base.Add(8 * time.Second)},
		{ID: ids.failed, Ref: "main", SHA: strings.Repeat("b2", 20), Status: "failed",
			Labels: map[string][]string{"tier": {"regression"}, "stage": {"sit"}}, CreatedAt: base.Add(-20 * time.Minute), UpdatedAt: base.Add(-19 * time.Minute)},
		{ID: "run-20261215c", Ref: "feat/PAY-42", SHA: strings.Repeat("c3", 20), Status: "error",
			CreatedAt: base.Add(-40 * time.Minute), UpdatedAt: base.Add(-39 * time.Minute)},
		{ID: "run-20261215d", Ref: "main", SHA: strings.Repeat("d4", 20), Status: "timed_out",
			CreatedAt: base.Add(-time.Hour), UpdatedAt: base.Add(-50 * time.Minute)},
		{ID: "run-20261214a", Ref: "main", SHA: strings.Repeat("e5", 20), Status: "passed",
			CreatedAt: base.Add(-20 * time.Hour), UpdatedAt: base.Add(-20*time.Hour + 6*time.Second)},
	}
	for _, run := range runs {
		if err := st.Put(ctx, run); err != nil {
			return seeded{}, err
		}
	}

	passedReport := `{"SuiteDescription":"` + suiteName + `","SuiteSucceeded":true,"RunTime":6400000000,"SpecReports":[` +
		`{"LeafNodeText":"Login and add to cart","State":"passed","StartTime":"2026-12-15T10:30:02Z","RunTime":3000000000},` +
		`{"LeafNodeText":"Checkout","State":"passed","StartTime":"2026-12-15T10:30:05Z","RunTime":2600000000}]}`
	failedReport := `{"SuiteDescription":"` + suiteName + `","SuiteSucceeded":false,"RunTime":4200000000,"SpecReports":[` +
		`{"LeafNodeText":"Login and add to cart","State":"passed","StartTime":"2026-12-15T10:10:01Z","RunTime":2800000000},` +
		`{"LeafNodeText":"Checkout","State":"failed","StartTime":"2026-12-15T10:10:04Z","RunTime":1200000000,"Failure":{"Message":"status is 500"}}]}`
	for id, report := range map[string]string{ids.passed: passedReport, ids.failed: failedReport} {
		if err := st.PutArtifact(ctx, id, "ginkgo.json", []byte(report)); err != nil {
			return seeded{}, err
		}
		if err := st.PutArtifact(ctx, id, "timings.json", []byte(timingsJSON)); err != nil {
			return seeded{}, err
		}
	}
	if err := st.PutArtifact(ctx, ids.passed, "events.jsonl", []byte(eventsJSON)); err != nil {
		return seeded{}, err
	}
	if err := st.PutArtifact(ctx, ids.failed, "events.jsonl", []byte(failedEventsJSON)); err != nil {
		return seeded{}, err
	}
	if err := st.PutArtifact(ctx, "run-20261215c", "error.txt", []byte("workspace: fetch: authentication failed")); err != nil {
		return seeded{}, err
	}
	if err := st.PutArtifact(ctx, "run-20261215d", "timeout.txt", []byte("serve: run deadline exceeded after 30m0s")); err != nil {
		return seeded{}, err
	}
	return ids, nil
}

const timingsJSON = `{
  "validating": 2,
  "provisioning": {"total_ms": 4120, "fetch_ms": 3800, "worktree_ms": 320},
  "building": {"total_ms": 19100, "cache_hit": false},
  "running": {"total_ms": 6400, "setup_ms": 120, "execute_wall_ms": 5600, "execute_busy_ms": 5600, "teardown_ms": 680},
  "collecting": {"total_ms": 210, "events_ms": 90, "report_ms": 80, "artifacts_ms": 40},
  "total_ms": 29832,
  "slowest_specs": [{"name": "Login and add to cart", "ms": 3000}, {"name": "Checkout", "ms": 2600}]
}`

const eventsJSON = `{"type":"suite_start","timestamp":"2026-12-15T10:30:01Z","data":{"mode":"real"}}
{"type":"scenario_start","timestamp":"2026-12-15T10:30:02Z","data":{"name":"Login and add to cart"}}
{"type":"step","timestamp":"2026-12-15T10:30:02Z","data":{"step":"POST /login","state":"passed","status":200}}
{"type":"assertion","timestamp":"2026-12-15T10:30:03Z","data":{"kind":"status","expected":200,"actual":200}}
{"type":"scenario_end","timestamp":"2026-12-15T10:30:05Z","data":{"name":"Login and add to cart","state":"passed"}}
{"type":"scenario_start","timestamp":"2026-12-15T10:30:05Z","data":{"name":"Checkout"}}
{"type":"step","timestamp":"2026-12-15T10:30:06Z","data":{"step":"POST /orders","state":"passed","status":201}}
{"type":"scenario_end","timestamp":"2026-12-15T10:30:07Z","data":{"name":"Checkout","state":"passed"}}
{"type":"suite_end","timestamp":"2026-12-15T10:30:08Z","data":null}
`

const failedEventsJSON = `{"type":"suite_start","timestamp":"2026-12-15T10:10:00Z","data":{"mode":"real"}}
{"type":"scenario_start","timestamp":"2026-12-15T10:10:01Z","data":{"name":"Login and add to cart"}}
{"type":"scenario_end","timestamp":"2026-12-15T10:10:03Z","data":{"name":"Login and add to cart","state":"passed"}}
{"type":"scenario_start","timestamp":"2026-12-15T10:10:04Z","data":{"name":"Checkout"}}
{"type":"assertion","timestamp":"2026-12-15T10:10:05Z","data":{"kind":"status","expected":201,"actual":500}}
{"type":"scenario_end","timestamp":"2026-12-15T10:10:05Z","data":{"name":"Checkout","state":"failed"}}
{"type":"suite_end","timestamp":"2026-12-15T10:10:06Z","data":null}
`

func build(out, pkg string) error {
	cmd := exec.Command("go", "build", "-o", out, pkg)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("build %s: %w", pkg, err)
	}
	return nil
}

func freePort() (string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer listener.Close()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	return port, err
}

func waitHealthy(url string) error {
	client := http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get(url)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("%s never became healthy", url)
}

func fetch(url string) (string, error) {
	client := http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}
	return string(body), nil
}

// mapTarget resolves a live href to a captured page, ignoring a query string
// (filters and report formats share a page here).
func mapTarget(raw string, links map[string]string) string {
	if target, ok := links[raw]; ok {
		return target
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "#"
	}
	if target, ok := links[parsed.Path]; ok {
		return target
	}
	return "#"
}

var (
	scriptTag   = regexp.MustCompile(`(?is)<script[^>]*src="/static/[^"]*"[^>]*>\s*</script>`)
	hrefAttr    = regexp.MustCompile(`href="(/[^"]*)"`)
	formTag     = regexp.MustCompile(`<form([^>]*)>`)
	actionAttr  = regexp.MustCompile(`action="(/[^"]*)"`)
	eventsURL   = regexp.MustCompile(`data-events-url="[^"]*"`)
	csrfField   = regexp.MustCompile(`name="csrf_token" value="[^"]*"`)
	bodyTag     = regexp.MustCompile(`<body[^>]*>`)
	generatedID = regexp.MustCompile(`id-[A-Za-z0-9]{6,}`)
)

// rewrite makes a live console page work as a static file: scripts and assets
// are dropped or localised, links point at captured pages, and a banner says
// what the reader is looking at.
func rewrite(page string, links map[string]string) string {
	// templ generates random element ids per render; number them so two runs
	// of the snapshot are byte-identical.
	ids := map[string]string{}
	next := 0
	page = generatedID.ReplaceAllStringFunc(page, func(token string) string {
		if mapped, ok := ids[token]; ok {
			return mapped
		}
		next++
		mapped := fmt.Sprintf("preview-%d", next)
		ids[token] = mapped
		return mapped
	})
	page = scriptTag.ReplaceAllString(page, "")
	page = strings.ReplaceAll(page, `href="/static/app.css"`, `href="app.css"`)
	page = hrefAttr.ReplaceAllStringFunc(page, func(match string) string {
		raw := strings.TrimSuffix(strings.TrimPrefix(match, `href="`), `"`)
		return `href="` + mapTarget(raw, links) + `"`
	})
	page = actionAttr.ReplaceAllString(page, `action="#"`)
	page = formTag.ReplaceAllString(page, `<form$1 onsubmit="return false;">`)
	page = eventsURL.ReplaceAllString(page, `data-events-url="#"`)
	page = csrfField.ReplaceAllString(page, `name="csrf_token" value="static-preview"`)
	banner := `<div class="mb-4 rounded-xl border border-border bg-card px-4 py-3 text-sm text-muted-foreground">` +
		`Static snapshot of the gokata console over a seeded store. Buttons and filters are inert; ` +
		`run <code>gokata demo init</code>, <code>gokata serve</code> and <code>gokata-web</code> locally for the live console.</div>`
	page = bodyTag.ReplaceAllStringFunc(page, func(tag string) string { return tag + banner })
	return page
}
