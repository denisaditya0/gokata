package serve

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"github.com/denisaditya0/gokata/astx"
	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/suite"
)

// ProjectModelLoader serves a project's suite model, loaded from its branch.
type ProjectModelLoader interface {
	Model(ctx context.Context, project string) (suite.Model, error)
}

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

// Model implements ProjectModelLoader for one repository.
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
	r.modelSHA, r.modelData = sha, model
	return model, nil
}

// loadCheckoutModel builds a suite model from a checkout: Go registrations when
// the suite config says so (or only tests/scenarios exists), YAML otherwise.
// Static keyword extraction runs the same way the server start does.
func loadCheckoutModel(checkout string) (suite.Model, error) {
	source := ""
	for _, name := range []string{"gokata.yml", "config.yaml"} {
		path := filepath.Join(checkout, name)
		if _, err := os.Stat(path); err != nil {
			continue
		}
		cfg, err := config.Load(path)
		if err != nil {
			return suite.Model{}, err
		}
		source = cfg.Authoring.Source
		break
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
	var err error
	if source == "go" {
		scenarios, err = suite.LoadScenarioGoDir(filepath.Join(checkout, "tests", "scenarios"))
	} else {
		scenarios, err = suite.LoadScenarioDir(filepath.Join(checkout, "scenarios"))
	}
	if err != nil {
		return suite.Model{}, err
	}
	model := suite.BuildModel(scenarios)
	if scan, scanErr := astx.ScanDir(filepath.Join(checkout, "tests", "steps")); scanErr == nil {
		model.Keywords = astx.ModelKeywords(scan.Keywords)
	}
	return model, nil
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
