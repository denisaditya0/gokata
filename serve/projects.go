package serve

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/denisaditya0/gokata/store"
	"github.com/denisaditya0/gokata/suite"
	"github.com/denisaditya0/gokata/workspace"
)

// Project is one repository the server can run.
type Project struct {
	Name           string
	Repo           string
	Branch         string
	SuitePkg       string
	Timeout        time.Duration
	MaxConcurrency int
	Auth           workspace.Auth
}

// ErrUnknownProject reports a request for a project the server does not have.
var ErrUnknownProject = errors.New("serve: unknown project")

// ProjectResolver maps a request's project to its canonical name.
type ProjectResolver interface {
	ResolveProject(name string) (string, error)
}

// ProjectLister exposes the configured project names.
type ProjectLister interface {
	Names() []string
}

// ProjectRefs lists a project's branches and tags.
type ProjectRefs interface {
	Refs(ctx context.Context, project string, refresh bool) (workspace.Refs, error)
}

// ProjectDefaults reports a project's configured default ref.
type ProjectDefaults interface {
	DefaultBranch(project string) string
}

// DeadlineController exposes and changes a live run's deadline.
type DeadlineController interface {
	Deadline(runID string) (limit, remaining time.Duration, err error)
	SetDeadline(runID string, limit time.Duration) (time.Duration, error)
}

var projectName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

type projectsFile struct {
	Projects map[string]projectConfig `yaml:"projects"`
}

type projectConfig struct {
	Repo           string     `yaml:"repo"`
	Branch         string     `yaml:"branch"`
	SuitePkg       string     `yaml:"suite_pkg"`
	Timeout        string     `yaml:"timeout"`
	MaxConcurrency int        `yaml:"max_concurrency"`
	Auth           authConfig `yaml:"auth"`
}

type authConfig struct {
	SSHKeyFile string `yaml:"ssh_key_file"`
	TokenFile  string `yaml:"token_file"`
	TokenEnv   string `yaml:"token_env"`
	Username   string `yaml:"username"`
}

// LoadProjects reads the serve-only registry. Unknown keys, unknown names and
// missing secrets fail at boot, not on the first run.
func LoadProjects(path string) ([]Project, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true) // a typo'd key is an error, not silently ignored
	var file projectsFile
	if err := dec.Decode(&file); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(file.Projects) == 0 {
		return nil, fmt.Errorf("%s: no projects defined", path)
	}

	base := filepath.Dir(path)
	names := make([]string, 0, len(file.Projects))
	for name := range file.Projects {
		names = append(names, name)
	}
	sort.Strings(names)

	out := make([]Project, 0, len(names))
	for _, name := range names {
		entry := file.Projects[name]
		if !projectName.MatchString(name) {
			return nil, fmt.Errorf("%s: project %q: name must be lowercase letters, digits, - or _", path, name)
		}
		if entry.Repo == "" {
			return nil, fmt.Errorf("%s: project %q: repo is required", path, name)
		}
		if workspace.HasCredentials(entry.Repo) {
			return nil, fmt.Errorf("%s: project %q: repo carries credentials; use auth", path, name)
		}
		pkg := entry.SuitePkg
		if pkg == "" {
			pkg = "./tests/scenarios"
		}
		branch := ""
		if entry.Branch != "" {
			branch, err = workspace.ParseBranch(entry.Branch)
			if err != nil {
				return nil, fmt.Errorf("%s: project %q: %w", path, name, err)
			}
		}
		timeout := time.Duration(0)
		if entry.Timeout != "" {
			timeout, err = time.ParseDuration(entry.Timeout)
			if err != nil || timeout <= 0 {
				return nil, fmt.Errorf("%s: project %q: timeout must be a positive duration such as 30m", path, name)
			}
		}
		if entry.MaxConcurrency < 0 {
			return nil, fmt.Errorf("%s: project %q: max_concurrency must be non-negative", path, name)
		}
		auth := workspace.Auth{
			SSHKeyFile: resolvePath(base, entry.Auth.SSHKeyFile),
			TokenFile:  resolvePath(base, entry.Auth.TokenFile),
			TokenEnv:   entry.Auth.TokenEnv,
			Username:   entry.Auth.Username,
		}
		if err := auth.Validate(); err != nil {
			return nil, fmt.Errorf("%s: project %q: %w", path, name, err)
		}
		if err := checkSecrets(auth); err != nil {
			return nil, fmt.Errorf("%s: project %q: %w", path, name, err)
		}
		out = append(out, Project{
			Name: name, Repo: entry.Repo, Branch: branch, SuitePkg: pkg,
			Timeout: timeout, MaxConcurrency: entry.MaxConcurrency, Auth: auth,
		})
	}
	return out, nil
}

// checkSecrets fails fast when a configured credential is not present yet.
func checkSecrets(auth workspace.Auth) error {
	for _, path := range []string{auth.SSHKeyFile, auth.TokenFile} {
		if path == "" {
			continue
		}
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("auth: %v", err)
		}
	}
	if auth.TokenEnv != "" && strings.TrimSpace(os.Getenv(auth.TokenEnv)) == "" {
		return fmt.Errorf("auth: token env %s is not set", auth.TokenEnv)
	}
	return nil
}

func resolvePath(base, value string) string {
	if value == "" || filepath.IsAbs(value) {
		return value
	}
	return filepath.Join(base, value)
}

// Projects routes runs to the runner that owns their project.
type Projects struct {
	byName map[string]Runner
	order  []string

	mu    sync.Mutex
	owner map[string]Runner
}

// NewProjects builds a dispatcher over one runner per project.
func NewProjects(runners map[string]Runner) (*Projects, error) {
	if len(runners) == 0 {
		return nil, fmt.Errorf("serve: no projects configured")
	}
	p := &Projects{byName: runners, owner: map[string]Runner{}}
	for name := range runners {
		p.order = append(p.order, name)
	}
	sort.Strings(p.order)
	return p, nil
}

// ResolveProject names the project a request selects. A single configured
// project is the default.
func (p *Projects) ResolveProject(name string) (string, error) {
	if name == "" {
		if len(p.order) == 1 {
			return p.order[0], nil
		}
		return "", fmt.Errorf("project is required when several are configured")
	}
	if _, ok := p.byName[name]; !ok {
		return "", fmt.Errorf("%w %q", ErrUnknownProject, name)
	}
	return name, nil
}

// DefaultBranch implements ProjectDefaults.
// Model implements ProjectModelLoader.
func (p *Projects) Model(ctx context.Context, project string) (suite.Model, error) {
	runner, ok := p.byName[project]
	if !ok {
		return suite.Model{}, fmt.Errorf("%w %q", ErrUnknownProject, project)
	}
	loader, ok := runner.(ProjectModelLoader)
	if !ok {
		return suite.Model{}, fmt.Errorf("serve: project %q cannot load a suite model", project)
	}
	return loader.Model(ctx, project)
}

// Refs implements ProjectRefs.
func (p *Projects) Refs(ctx context.Context, project string, refresh bool) (workspace.Refs, error) {
	runner, ok := p.byName[project]
	if !ok {
		return workspace.Refs{}, fmt.Errorf("%w %q", ErrUnknownProject, project)
	}
	provider, ok := runner.(ProjectRefs)
	if !ok {
		return workspace.Refs{}, fmt.Errorf("serve: project %q has no repository", project)
	}
	return provider.Refs(ctx, project, refresh)
}

// DefaultBranch implements ProjectDefaults.
func (p *Projects) DefaultBranch(project string) string {
	runner, ok := p.byName[project]
	if !ok {
		return ""
	}
	if defaults, ok := runner.(ProjectDefaults); ok {
		return defaults.DefaultBranch(project)
	}
	return ""
}

// Deadline implements DeadlineController for the owning runner.
func (p *Projects) Deadline(id string) (limit, remaining time.Duration, err error) {
	p.mu.Lock()
	runner := p.owner[id]
	p.mu.Unlock()
	controller, ok := runner.(DeadlineController)
	if runner == nil || !ok {
		return 0, 0, fmt.Errorf("%w: run %s is not live", store.ErrNotFound, id)
	}
	return controller.Deadline(id)
}

// SetDeadline implements DeadlineController for the owning runner.
func (p *Projects) SetDeadline(id string, limit time.Duration) (time.Duration, error) {
	p.mu.Lock()
	runner := p.owner[id]
	p.mu.Unlock()
	controller, ok := runner.(DeadlineController)
	if runner == nil || !ok {
		return 0, fmt.Errorf("%w: run %s is not live", store.ErrNotFound, id)
	}
	return controller.SetDeadline(id, limit)
}

// Names implements ProjectLister.
func (p *Projects) Names() []string { return append([]string(nil), p.order...) }

func (p *Projects) ValidateRequest(req RunRequest) error {
	name, err := p.ResolveProject(req.Project)
	if err != nil {
		return err
	}
	if validator, ok := p.byName[name].(RequestValidator); ok {
		return validator.ValidateRequest(req)
	}
	return nil
}

func (p *Projects) Start(ctx context.Context, run store.Run, req RunRequest) error {
	name, err := p.ResolveProject(req.Project)
	if err != nil {
		return err
	}
	runner := p.byName[name]
	run.Project = name
	p.mu.Lock()
	p.owner[run.ID] = runner
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.owner, run.ID)
		p.mu.Unlock()
	}()
	return runner.Start(ctx, run, req)
}

// Cancel routes to the owning runner so the process stops. A run with no live
// owner is only marked cancelled, which any runner's store does.
func (p *Projects) Cancel(ctx context.Context, id string) error {
	p.mu.Lock()
	runner := p.owner[id]
	p.mu.Unlock()
	if runner == nil {
		runner = p.byName[p.order[0]]
	}
	return runner.Cancel(ctx, id)
}
