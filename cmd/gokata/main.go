// Command gokata is the CLI for the gokata test framework.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/denisaditya0/gokata/astx"
	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/events"
	"github.com/denisaditya0/gokata/lint"
	"github.com/denisaditya0/gokata/report"
	"github.com/denisaditya0/gokata/serve"
	"github.com/denisaditya0/gokata/store"
	_ "github.com/denisaditya0/gokata/store/sqlite"
	"github.com/denisaditya0/gokata/suite"
	"github.com/denisaditya0/gokata/workspace"
)

// version is stamped at release time via -ldflags "-X main.version=v0.8.0".
var version = devVersion

const devVersion = "0.0.2-dev"

// resolveVersion prefers the ldflags stamp, then the Go module version that
// `go install ...@tag` embeds, so installed binaries report their tag.
func resolveVersion(stamped, build string) string {
	if stamped != "" && stamped != devVersion {
		return stamped
	}
	if build != "" && build != "(devel)" {
		return build
	}
	return devVersion
}

func resolvedVersion() string {
	build := ""
	if info, ok := debug.ReadBuildInfo(); ok {
		build = info.Main.Version
	}
	return resolveVersion(version, build)
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		usage(os.Stderr)
		os.Exit(2)
	}
	switch args[0] {
	case "--version", "version":
		fmt.Printf("gokata %s (suite model v%d)\n", resolvedVersion(), suite.ModelVersion)
	case "suite":
		os.Exit(runSuite(args[1:]))
	case "astx":
		os.Exit(runAstx(args[1:]))
	case "lint":
		os.Exit(runLint(args[1:]))
	case "gen":
		os.Exit(runGen(args[1:]))
	case "serve":
		os.Exit(runServe(args[1:]))
	case "run":
		os.Exit(runRun(args[1:]))
	case "report":
		os.Exit(runReport(args[1:]))
	case "gate":
		os.Exit(runGate(args[1:]))
	case "import":
		os.Exit(runImport(args[1:]))
	case "demo":
		os.Exit(runDemo(args[1:]))
	case "prune":
		os.Exit(runPrune(args[1:]))
	case "doc":
		os.Exit(runDoc(args[1:]))
	case "askpass":
		// Internal: git runs this as GIT_ASKPASS. Not listed in usage.
		os.Exit(runAskpass(args[1:]))
	case "--help", "-h", "help":
		usage(os.Stdout)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", args[0])
		usage(os.Stderr)
		os.Exit(2)
	}
}

func usage(w *os.File) {
	fmt.Fprintln(w, "usage: gokata <command> [args]")
	fmt.Fprintln(w, "  version           print CLI version and suite-model version")
	fmt.Fprintln(w, "  suite [path]      parse YAML scenarios, or RunScenarios Go AST in go-authoritative mode")
	fmt.Fprintln(w, "  suite --schema    print scenario.schema.json (linter layer 1)")
	fmt.Fprintln(w, "  suite --events F --steps DIR  enrich the model with a scan stream + astx detail")
	fmt.Fprintln(w, "  astx [path]       extract keywords from Go source (default ./tests/steps)")
	fmt.Fprintln(w, "  lint              lint scenarios + keywords (--json --scenarios DIR --steps DIR --config FILE)")
	fmt.Fprintln(w, "  gen               YAML-authoritative suites only: render Go registrations (--scenarios DIR --out FILE --package NAME)")
	fmt.Fprintln(w, "  serve             REST /v1 on --addr (flags: --store DIR --scenarios DIR --steps DIR --binary PATH | --repo URL | --projects FILE --workspace DIR --suite-pkg PKG --data-env ENV --run-timeout DUR --concurrency N --retain-runs N --retain-age DUR --dev --pprof)")
	fmt.Fprintln(w, "  run               execute a suite binary (--binary PATH --mode real|dry|scan --filter F --seed N --flake-attempts N --data-env ENV --store DIR --config FILE)")
	fmt.Fprintln(w, "  report [runId]    render a stored run (--format json|junit|markdown|html --out FILE --store DIR --id ID --config FILE)")
	fmt.Fprintln(w, "  gate [runId]      apply a quality policy (--min-pass-rate 0.95 --max-failures N --max-flakes N --require-pass=false --json); exit 3 on violation")
	fmt.Fprintln(w, "  import openapi    scaffold scenarios from an OpenAPI document (--spec FILE --service NAME --steps DIR --out FILE --force --strict)")
	fmt.Fprintln(w, "  demo init         scaffold a client suite (flags: --dir DIR --module PATH)")
	fmt.Fprintln(w, "  prune             remove stale workspace checkouts and builds (--workspace DIR --older-than DUR --dry-run)")
	fmt.Fprintln(w, "  doc               regenerate gokata.yml docs from config/config.go (--out DIR --check)")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "emits use GOKATA_MODE/GOKATA_EMIT; see DESIGN.md §10.2 for the phase log")
}

// runServe exposes the suite model and run lifecycle over REST /v1.
func runServe(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "listen address (loopback by default)")
	storeDir := fs.String("store", "reports", "run store directory (ignored when plugins.store is configured)")
	scenarios := fs.String("scenarios", "scenarios", "scenario dir or file")
	steps := fs.String("steps", "tests/steps", "keyword source dir")
	binary := fs.String("binary", "", "compiled suite binary (enables POST /v1/runs)")
	repo := fs.String("repo", "", "client suite git URL/path (enables ref-based runs)")
	projects := fs.String("projects", "", "YAML registry of repositories (mutually exclusive with --repo, --binary and --dev)")
	workspaceDir := fs.String("workspace", ".gokata/workspace", "workspace root for mirror, checkouts and build cache")
	suitePkg := fs.String("suite-pkg", "./tests/scenarios", "Go package compiled by go test -c")
	dataEnv := fs.String("data-env", "", "fixture environment passed to the suite (e.g. sit)")
	dev := fs.Bool("dev", false, "dev mode: build cache keyed by working-tree content")
	pprof := fs.Bool("pprof", false, "expose /debug/pprof/ on the API server")
	runTimeout := fs.Duration("run-timeout", 30*time.Minute, "run deadline after validation (0 disables)")
	maxRunTimeout := fs.Duration("max-run-timeout", 6*time.Hour, "cap for a request-supplied timeout (0 disables the cap)")
	killGrace := fs.Duration("kill-grace", 10*time.Second, "how long a stopped suite may take to exit before it is killed")
	concurrency := fs.Int("concurrency", 1, "runs executed at once across all projects")
	maxProcs := fs.Int("max-procs", runtime.NumCPU(), "cap on suite processes per run (0 = runtime.NumCPU())")
	modelRefresh := fs.Duration("model-refresh", time.Minute, "reuse a project suite model this long before checking git (0 = every request)")
	retainRuns := fs.Int("retain-runs", 0, "keep at most N runs (0 = no count limit)")
	retainAge := fs.Duration("retain-age", 0, "drop runs older than this (0 = no age limit)")
	retainInterval := fs.Duration("retain-interval", time.Hour, "how often retention runs")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *binary != "" && *repo != "" {
		fmt.Fprintln(os.Stderr, "serve: --binary and --repo are mutually exclusive")
		return 2
	}
	if *runTimeout < 0 || *maxRunTimeout < 0 || *killGrace < 0 {
		fmt.Fprintln(os.Stderr, "serve: --run-timeout, --max-run-timeout and --kill-grace must be non-negative")
		return 2
	}
	if *concurrency < 1 {
		fmt.Fprintln(os.Stderr, "serve: --concurrency must be at least 1")
		return 2
	}
	if *modelRefresh < 0 {
		fmt.Fprintln(os.Stderr, "serve: --model-refresh must be non-negative")
		return 2
	}
	if *maxProcs < 0 {
		fmt.Fprintln(os.Stderr, "serve: --max-procs must be non-negative")
		return 2
	}
	if *retainRuns < 0 || *retainAge < 0 || *retainInterval <= 0 {
		fmt.Fprintln(os.Stderr, "serve: retention values must be non-negative and --retain-interval positive")
		return 2
	}
	if *maxRunTimeout > 0 && *runTimeout > *maxRunTimeout {
		fmt.Fprintln(os.Stderr, "serve: --run-timeout must not exceed --max-run-timeout")
		return 2
	}
	if *projects != "" {
		switch {
		case *binary != "":
			fmt.Fprintln(os.Stderr, "serve: --projects and --binary are mutually exclusive")
			return 2
		case *repo != "":
			fmt.Fprintln(os.Stderr, "serve: --projects and --repo are mutually exclusive")
			return 2
		case *dev:
			fmt.Fprintln(os.Stderr, "serve: --projects does not support --dev")
			return 2
		}
		suitePkgSet := false
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "suite-pkg" {
				suitePkgSet = true
			}
		})
		if suitePkgSet {
			fmt.Fprintln(os.Stderr, "serve: --suite-pkg belongs in each project's suite_pkg")
			return 2
		}
	}
	if *dev {
		if *repo == "" || strings.Contains(*repo, "://") || scpLike(*repo) {
			fmt.Fprintln(os.Stderr, "serve: --dev requires a local --repo path")
			return 2
		}
		info, statErr := os.Stat(*repo)
		if statErr != nil || !info.IsDir() {
			fmt.Fprintf(os.Stderr, "serve: --dev repo must be an existing directory: %s\n", *repo)
			return 2
		}
		if _, gitErr := os.Stat(filepath.Join(*repo, ".git")); gitErr != nil {
			fmt.Fprintf(os.Stderr, "serve: --dev repo is not a git checkout: %s\n", *repo)
			return 2
		}
	}

	cfg, err := config.Load("")
	if err != nil {
		fmt.Fprintf(os.Stderr, "serve: %v\n", err)
		return 1
	}

	var parsed []suite.Scenario
	if cfg.Authoring.Source == "go" {
		goDir := filepath.Join(filepath.Dir(filepath.Clean(*scenarios)), "tests", "scenarios")
		parsed, err = suite.LoadScenarioGoDir(goDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "serve: %v\n", err)
			return 1
		}
	} else {
		info, statErr := os.Stat(*scenarios)
		if statErr == nil {
			if info.IsDir() {
				parsed, err = suite.LoadScenarioDir(*scenarios)
			} else {
				parsed, err = suite.LoadScenarioFile(*scenarios)
			}
			if err != nil {
				fmt.Fprintf(os.Stderr, "✗ %v\n", err)
				return 1
			}
		} else if *repo == "" && *projects == "" {
			fmt.Fprintf(os.Stderr, "serve: %v\n", statErr)
			return 1
		}
	}
	templateRoot := "."
	if cfg.Path != "" {
		templateRoot = filepath.Dir(cfg.Path)
	}
	if err := report.ApplyTemplates(cfg.Plugins, templateRoot); err != nil {
		fmt.Fprintf(os.Stderr, "serve: %v\n", err)
		return 1
	}
	st, err := store.FromConfig(cfg.Plugins, *storeDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "serve: %v\n", err)
		return 1
	}
	if closer, ok := st.(interface{ Close() error }); ok {
		defer closer.Close()
	}
	model := suite.BuildModel(parsed)
	if scan, scanErr := astx.ScanDir(*steps); scanErr == nil {
		model.Keywords = astx.ModelKeywords(scan.Keywords)
	} else {
		fmt.Fprintf(os.Stderr, "serve: keyword scan: %v\n", scanErr)
	}
	srv := serve.New(st, model)
	srv.MaxProcs = *maxProcs
	srv.ScenariosDir = *scenarios
	srv.StepsDir = *steps
	srv.ConfigPath = cfg.Path
	srv.Pprof = *pprof
	switch {
	case *binary != "":
		srv.Runner = &serve.LocalRunner{
			Binary: *binary, Store: st, LocalModel: model,
			RunTimeout: *runTimeout, MaxRunTimeout: *maxRunTimeout, KillGrace: *killGrace, MaxProcs: *maxProcs,
			EventsOwner: cfg.Events.Owner, DataSource: cfg.Data.Source,
			DataEnv: *dataEnv, RunContext: cfg.RunContext,
		}
	case *repo != "":
		repoURL := *repo
		if !strings.Contains(repoURL, "://") && !filepath.IsAbs(repoURL) && !scpLike(repoURL) {
			repoURL, err = filepath.Abs(repoURL)
			if err != nil {
				fmt.Fprintf(os.Stderr, "serve: repo: %v\n", err)
				return 1
			}
		}
		wsRoot, err := filepath.Abs(*workspaceDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "serve: workspace: %v\n", err)
			return 1
		}
		ws, err := workspace.New(wsRoot)
		if err != nil {
			fmt.Fprintf(os.Stderr, "serve: workspace: %v\n", err)
			return 1
		}
		runner := &serve.LocalRunner{
			Store: st, Workspace: ws, RepoURL: repoURL, SuitePkg: *suitePkg, LocalModel: model, ModelRefresh: *modelRefresh,
			Project:    "default",
			RunTimeout: *runTimeout, MaxRunTimeout: *maxRunTimeout, KillGrace: *killGrace, MaxProcs: *maxProcs,
			EventsOwner: cfg.Events.Owner, DataSource: cfg.Data.Source,
			DataEnv: *dataEnv, RunContext: cfg.RunContext, Dev: *dev,
		}
		srv.Runner = runner
		if *dev {
			salt := make([]byte, 16)
			if _, err := rand.Read(salt); err != nil {
				fmt.Fprintf(os.Stderr, "serve: dev salt: %v\n", err)
				return 1
			}
			srv.Source = &serve.SourceService{
				Workspace: ws, Repo: repoURL, SuitePkg: *suitePkg,
				Salt: hex.EncodeToString(salt),
			}
		}
	case *projects != "":
		wsRoot, err := filepath.Abs(*workspaceDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "serve: workspace: %v\n", err)
			return 1
		}
		ws, err := workspace.New(wsRoot)
		if err != nil {
			fmt.Fprintf(os.Stderr, "serve: workspace: %v\n", err)
			return 1
		}
		list, err := serve.LoadProjects(*projects)
		if err != nil {
			fmt.Fprintf(os.Stderr, "serve: %v\n", err)
			return 1
		}
		runners := make(map[string]serve.Runner, len(list))
		for _, p := range list {
			limit := p.Timeout
			if limit == 0 {
				limit = *runTimeout
			}
			runners[p.Name] = &serve.LocalRunner{
				Store: st, Workspace: ws, RepoURL: p.Repo, SuitePkg: p.SuitePkg,
				Project: p.Name, DefaultRef: p.Branch, Auth: p.Auth,
				RunTimeout: limit, MaxRunTimeout: *maxRunTimeout, KillGrace: *killGrace, ModelRefresh: *modelRefresh, MaxProcs: *maxProcs,
				EventsOwner: cfg.Events.Owner, DataSource: cfg.Data.Source,
				DataEnv: *dataEnv, RunContext: cfg.RunContext,
			}
		}
		group, err := serve.NewProjects(runners)
		if err != nil {
			fmt.Fprintf(os.Stderr, "serve: %v\n", err)
			return 1
		}
		caps := make(map[string]int, len(list))
		for _, p := range list {
			caps[p.Name] = p.MaxConcurrency
		}
		srv.Runner = serve.NewSupervisor(group, st, *concurrency, caps)
	}
	// Optional auth: set GOKATA_AUTH_USER plus a password (or password file).
	auth, err := serve.BasicAuthFromEnv()
	if err != nil {
		fmt.Fprintf(os.Stderr, "serve: %v\n", err)
		return 1
	}
	srv.Auth = auth
	if openBind(*addr, auth) {
		fmt.Fprintln(os.Stderr, "gokata: warning: non-loopback bind without authentication; set GOKATA_AUTH_* or put auth/TLS in front")
	}
	fmt.Fprintf(os.Stderr, "gokata: serving /v1 on %s\n", *addr)
	return serveHTTP(srv, *addr, store.Policy{MaxRuns: *retainRuns, MaxAge: *retainAge}, *retainInterval)
}

// serveHTTP runs the API until a signal arrives, then drains requests and live
// runs before returning.
func serveHTTP(srv *serve.Server, addr string, policy store.Policy, retainInterval time.Duration) int {
	if recovered, err := serve.RecoverRuns(context.Background(), srv.Store); err != nil {
		fmt.Fprintf(os.Stderr, "serve: recover interrupted runs: %v\n", err)
		return 1
	} else if recovered > 0 {
		fmt.Fprintf(os.Stderr, "gokata: marked %d interrupted run(s) as error\n", recovered)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if policy.MaxRuns > 0 || policy.MaxAge > 0 {
		go serve.RunRetention(ctx, srv.Store, policy, retainInterval)
	}

	server := &http.Server{Addr: addr, Handler: srv.Handler()}
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()

	select {
	case err := <-failed:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintf(os.Stderr, "serve: %v\n", err)
			return 1
		}
	case <-ctx.Done():
		fmt.Fprintln(os.Stderr, "gokata: draining")
		last := context.Background()
		if closer, ok := srv.Runner.(interface{ Close(context.Context) error }); ok {
			drainCtx, cancel := context.WithTimeout(last, 20*time.Second)
			_ = closer.Close(drainCtx)
			cancel()
		}
		shutdownCtx, cancel := context.WithTimeout(last, 20*time.Second)
		_ = server.Shutdown(shutdownCtx)
		cancel()
		<-failed
	}
	return 0
}

func scpLike(value string) bool {
	at := strings.Index(value, "@")
	return at > 0 && strings.Contains(value[at:], ":")
}

func openBind(addr string, auth serve.Middleware) bool {
	return auth == nil && !loopbackAddr(addr)
}

func loopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	host = strings.TrimSuffix(strings.Trim(host, "[]"), ".")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// runLint implements `gokata lint`: K/E/W findings; exit 1 on errors.
func runLint(args []string) int {
	fs := flag.NewFlagSet("lint", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "print findings as JSON")
	scenarios := fs.String("scenarios", "scenarios", "scenario directory")
	steps := fs.String("steps", "tests/steps", "keyword source directory")
	configPath := fs.String("config", "", "config file (default: search for gokata.yml)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "lint: %v\n", err)
		return 1
	}
	report, err := lint.RunPathsWithConfig(*scenarios, *steps, cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "lint: %v\n", err)
		return 1
	}

	if *jsonOut {
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "lint: render: %v\n", err)
			return 1
		}
		fmt.Println(string(data))
	} else {
		fmt.Print(report.Text())
	}

	if report.Errors > 0 {
		return 1
	}
	return 0
}

// runAstx implements `gokata astx`: static keyword extraction + findings.
func runAstx(args []string) int {
	path := "tests/steps"
	if len(args) > 0 {
		if len(args) > 1 || strings.HasPrefix(args[0], "-") {
			fmt.Fprintln(os.Stderr, "astx: usage: gokata astx [dir]")
			return 2
		}
		path = args[0]
	}
	scan, err := astx.ScanDir(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "astx: %v\n", err)
		return 1
	}
	data, err := json.MarshalIndent(scan, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "astx: render: %v\n", err)
		return 1
	}
	fmt.Println(string(data))
	return 0
}

// runSuite implements `gokata suite`: parse scenarios into the model, then
// optionally enrich it with astx keyword detail and a scan event stream.
func runSuite(args []string) int {
	var (
		wantSchema                 bool
		eventsPath, stepsDir, path string
	)
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--schema":
			wantSchema = true
		case a == "--events", a == "--steps":
			if i+1 >= len(args) {
				fmt.Fprintf(os.Stderr, "suite: %s needs a value\n", a)
				return 2
			}
			i++
			if a == "--events" {
				eventsPath = args[i]
			} else {
				stepsDir = args[i]
			}
		case strings.HasPrefix(a, "--events="):
			eventsPath = strings.TrimPrefix(a, "--events=")
		case strings.HasPrefix(a, "--steps="):
			stepsDir = strings.TrimPrefix(a, "--steps=")
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(os.Stderr, "suite: unknown flag %q\n", a)
			return 2
		default:
			if path != "" {
				fmt.Fprintln(os.Stderr, "suite: only one path allowed")
				return 2
			}
			path = a
		}
	}
	if path == "" {
		path = "scenarios"
	}

	if wantSchema {
		data, err := suite.ScenarioSchema()
		if err != nil {
			fmt.Fprintf(os.Stderr, "suite: schema: %v\n", err)
			return 1
		}
		fmt.Println(string(data))
		return 0
	}

	cfg, cfgErr := config.Load("")
	if cfgErr != nil {
		fmt.Fprintf(os.Stderr, "suite: %v\n", cfgErr)
		return 1
	}
	var err error
	var scenarios []suite.Scenario
	if cfg.Authoring.Source == "go" {
		goDir := filepath.Join(filepath.Dir(filepath.Clean(path)), "tests", "scenarios")
		scenarios, err = suite.LoadScenarioGoDir(goDir)
	} else {
		var info os.FileInfo
		info, err = os.Stat(path)
		if err == nil {
			if info.IsDir() {
				scenarios, err = suite.LoadScenarioDir(path)
			} else {
				scenarios, err = suite.LoadScenarioFile(path)
			}
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "✗ %v\n", err)
		return 1
	}

	model := suite.BuildModel(scenarios)
	if stepsDir != "" {
		scan, err := astx.ScanDir(stepsDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "suite: %v\n", err)
			return 1
		}
		model.Keywords = astx.ModelKeywords(scan.Keywords)
	}
	if eventsPath != "" {
		// Parallel suites write one stream per worker; fold them before reading
		// so a run never silently loses the scenarios on workers > 1.
		if err := events.Merge(eventsPath); err != nil {
			fmt.Fprintf(os.Stderr, "suite: events: %v\n", err)
			return 1
		}
		records, err := events.ReadFile(eventsPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "suite: %v\n", err)
			return 1
		}
		model = suite.Enrich(model, records)
	}

	data, err := model.RedactedJSON()
	if err != nil {
		fmt.Fprintf(os.Stderr, "suite: render: %v\n", err)
		return 1
	}
	fmt.Println(string(data))
	return 0
}
