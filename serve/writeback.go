package serve

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"

	"github.com/denisaditya0/gokata/astx"
	"github.com/denisaditya0/gokata/config"
	"github.com/denisaditya0/gokata/lint"
	"github.com/denisaditya0/gokata/suite"
)

// ScenarioWrite is the POST /v1/scenarios body: the target file and the full
// YAML document, so an edit replaces a file atomically.
type ScenarioWrite struct {
	File string `json:"file"`
	YAML string `json:"yaml"`
}

var scenarioFilePattern = regexp.MustCompile(`^[A-Za-z0-9_-]+\.ya?ml$`)

func (s *Server) listScenarios(w http.ResponseWriter, r *http.Request) {
	model, err := s.projectModel(r)
	if err != nil {
		writeModelError(w, err)
		return
	}
	data, err := redactJSON(model.Scenarios)
	if err != nil {
		writeInternalError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

// writeScenario validates with the same parser as the CLI, runs both lint
// passes, and only then replaces the authored YAML. Rejected writes leave the
// existing file untouched.
func (s *Server) writeScenario(w http.ResponseWriter, r *http.Request) {
	var req ScenarioWrite
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(&req); err != nil {
		http.Error(w, "scenarios: invalid body: "+err.Error(), http.StatusBadRequest)
		return
	}
	if !scenarioFilePattern.MatchString(req.File) {
		http.Error(w, "scenarios: invalid file name", http.StatusBadRequest)
		return
	}

	cfg, err := config.Load(s.ConfigPath)
	if err != nil {
		http.Error(w, "scenarios: config: "+err.Error(), http.StatusBadRequest)
		return
	}
	if cfg.Authoring.Source == "go" {
		http.Error(w, "scenarios: write-back requires YAML authoring (authoring.source: go)", http.StatusBadRequest)
		return
	}

	parsed, err := suite.ParseScenarioData([]byte(req.YAML))
	if err != nil {
		http.Error(w, "scenarios: "+err.Error(), http.StatusBadRequest)
		return
	}

	steps := s.StepsDir
	if steps == "" {
		steps = "tests/steps"
	}
	scan, err := astx.ScanDir(steps)
	if err != nil {
		http.Error(w, "scenarios: keyword scan: "+err.Error(), http.StatusBadRequest)
		return
	}
	report := lint.Run(suite.BuildModel(parsed), scan, cfg)
	if report.Errors > 0 {
		writeJSON(w, http.StatusConflict, report)
		return
	}

	dir := s.ScenariosDir
	if dir == "" {
		dir = "scenarios"
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		writeInternalError(w, err)
		return
	}
	tmp, err := os.CreateTemp(dir, ".tmp-")
	if err != nil {
		writeInternalError(w, err)
		return
	}
	name := tmp.Name()
	if _, err := tmp.Write([]byte(req.YAML)); err != nil {
		tmp.Close()
		os.Remove(name)
		writeInternalError(w, err)
		return
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		writeInternalError(w, err)
		return
	}
	// os.Rename replaces an existing file on both Unix and Windows.
	if err := os.Rename(name, filepath.Join(dir, req.File)); err != nil {
		os.Remove(name)
		writeInternalError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"file": req.File, "scenarios": len(parsed), "warnings": report.Warnings,
	})
}
