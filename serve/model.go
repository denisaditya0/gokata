package serve

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/denisaditya0/gokata/astx"
	"github.com/denisaditya0/gokata/suite"
)

// ProjectModelLoader serves a project's suite model, loaded from its branch.
type ProjectModelLoader interface {
	Model(ctx context.Context, project string) (suite.Model, error)
}

const (
	maxConfigBytes = 1 << 20  // gokata.yml in a checkout
	maxSuiteFiles  = 256      // scenarios or steps files
	maxSuiteBytes  = 16 << 20 // total suite source read into a model
)

// projectModel returns the model a request selects: the server-local model, or
// a project's model when ?project is given and the runner can load one.
func (s *Server) projectModel(r *http.Request) (suite.Model, error) {
	project := r.URL.Query().Get("project")
	if project == "" || s.Runner == nil {
		return s.Model, nil
	}
	loader, ok := s.Runner.(ProjectModelLoader)
	if !ok {
		return s.Model, nil
	}
	return loader.Model(r.Context(), project)
}

// writeModelError maps a model failure: an unknown project is a 404, anything
// else is a project configuration or load problem the operator can fix.
func writeModelError(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrUnknownProject) {
		http.NotFound(w, nil)
		return
	}
	http.Error(w, "suite: "+err.Error(), http.StatusBadRequest)
}

// Model implements ProjectModelLoader for one repository. A model is reused
// for ModelRefresh so console pages do not fetch from the remote on every
// request; the cache is keyed by resolved commit.
func (r *LocalRunner) Model(ctx context.Context, project string) (suite.Model, error) {
	if project != "" && r.Project != "" && project != r.Project {
		return suite.Model{}, fmt.Errorf("%w %q", ErrUnknownProject, project)
	}
	if r.Workspace == nil || r.RepoURL == "" {
		return suite.Model{}, fmt.Errorf("serve: this runner has no repository")
	}
	if r.DefaultRef == "" {
		if r.LocalModel.SuiteVersion != 0 {
			return r.LocalModel, nil
		}
		return suite.Model{}, fmt.Errorf("serve: project %q needs branch to load its suite model", r.Project)
	}
	if cached, ok := r.cachedModel(); ok {
		return cached, nil
	}

	checkout, sha, err := r.Workspace.Checkout(ctx, r.RepoURL, r.DefaultRef, r.Auth)
	if err != nil {
		return suite.Model{}, err
	}
	r.modelMu.Lock()
	defer r.modelMu.Unlock()
	if r.modelSHA == sha && r.modelData.SuiteVersion != 0 {
		return r.modelData, nil
	}
	model, err := loadCheckoutModel(checkout)
	if err != nil {
		return suite.Model{}, fmt.Errorf("serve: project %q: %w", r.Project, err)
	}
	r.modelSHA, r.modelData, r.modelAt = sha, model, time.Now()
	return model, nil
}

func (r *LocalRunner) cachedModel() (suite.Model, bool) {
	if r.ModelRefresh <= 0 {
		return suite.Model{}, false
	}
	r.modelMu.Lock()
	defer r.modelMu.Unlock()
	if r.modelData.SuiteVersion == 0 || time.Since(r.modelAt) >= r.ModelRefresh {
		return suite.Model{}, false
	}
	return r.modelData, true
}

// loadCheckoutModel builds a suite model from a checkout: Go registrations when
// the suite config says so (or only tests/scenarios exists), YAML otherwise.
// It reads only the authoring switch from a checkout's config, never TLS files:
// a model page must not depend on a client's unrelated transport settings.
func loadCheckoutModel(checkout string) (suite.Model, error) {
	source, err := checkoutAuthoringSource(checkout)
	if err != nil {
		return suite.Model{}, err
	}
	if source == "" {
		switch {
		case dirExists(filepath.Join(checkout, "scenarios")):
			source = "yaml"
		case dirExists(filepath.Join(checkout, "tests", "scenarios")):
			source = "go"
		default:
			source = "yaml"
		}
	}

	var scenarios []suite.Scenario
	if source == "go" {
		steps := filepath.Join(checkout, "tests", "steps")
		if err := dirWithin(steps, maxSuiteFiles, maxSuiteBytes); err != nil {
			return suite.Model{}, err
		}
		scenarios, err = suite.LoadScenarioGoDir(filepath.Join(checkout, "tests", "scenarios"))
	} else {
		dir := filepath.Join(checkout, "scenarios")
		if err := dirWithin(dir, maxSuiteFiles, maxSuiteBytes); err != nil {
			return suite.Model{}, err
		}
		scenarios, err = suite.LoadScenarioDir(dir)
	}
	if err != nil {
		return suite.Model{}, err
	}
	model := suite.BuildModel(scenarios)
	if source == "go" {
		if scan, scanErr := astx.ScanDir(filepath.Join(checkout, "tests", "steps")); scanErr == nil {
			model.Keywords = astx.ModelKeywords(scan.Keywords)
		}
	}
	return model, nil
}

// checkoutAuthoringSource reads just authoring.source. It deliberately does not
// run config.Load: that validates and loads TLS material, which a model page
// has no business touching.
func checkoutAuthoringSource(checkout string) (string, error) {
	for _, name := range []string{"gokata.yml", "config.yaml"} {
		path := filepath.Join(checkout, name)
		info, err := os.Stat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		if info.Size() > maxConfigBytes {
			return "", fmt.Errorf("%s is larger than %d bytes", name, maxConfigBytes)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		var cfg struct {
			Authoring struct {
				Source string `yaml:"source"`
			} `yaml:"authoring"`
		}
		if err := yaml.Unmarshal(raw, &cfg); err != nil {
			return "", fmt.Errorf("%s: %w", name, err)
		}
		switch cfg.Authoring.Source {
		case "", "yaml", "go":
			return cfg.Authoring.Source, nil
		default:
			return "", fmt.Errorf("%s: authoring.source must be yaml or go", name)
		}
	}
	return "", nil
}

// dirWithin bounds a suite source directory before it is parsed. A client
// repository controls these files; a model page must not read them without a
// ceiling.
func dirWithin(dir string, maxFiles int, maxBytes int64) error {
	var files int
	var total int64
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if entry.IsDir() || !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return nil
		}
		files++
		if files > maxFiles {
			return fmt.Errorf("%s has more than %d files", filepath.Base(dir), maxFiles)
		}
		total += info.Size()
		if total > maxBytes {
			return fmt.Errorf("%s is larger than %d bytes", filepath.Base(dir), maxBytes)
		}
		return nil
	})
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
