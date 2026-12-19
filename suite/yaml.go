package suite

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// ScenarioFile is the authoring format: one file per feature, a list of
// scenarios. Shape and example: DESIGN.md §4.1.
type ScenarioFile struct {
	Ordered   bool       `yaml:"ordered,omitempty" json:"ordered,omitempty"`
	Scenarios []Scenario `yaml:"scenarios" json:"scenarios"`
}

// LoadScenarioFile parses one file and checks each scenario (name, steps).
func LoadScenarioFile(path string) ([]Scenario, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	scenarios, err := ParseScenarioData(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return scenarios, nil
}

// ParseScenarioData applies the same strict parse and validation as a file,
// so API writes cannot introduce YAML the loader would later reject.
func ParseScenarioData(raw []byte) ([]Scenario, error) {
	var f ScenarioFile
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true) // a typo'd key is an error, not silently empty
	if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("invalid YAML: %w", err)
	}
	if len(f.Scenarios) == 0 {
		return nil, errors.New("no scenarios found (expected a top-level `scenarios:` list)")
	}
	out := make([]Scenario, 0, len(f.Scenarios))
	for i, sc := range f.Scenarios {
		if err := validateScenario(sc); err != nil {
			return nil, fmt.Errorf("scenarios[%d]: %w", i, err)
		}
		sc.Ordered = f.Ordered
		out = append(out, sc)
	}
	return out, nil
}

// LoadScenarioDir loads all *.yml/*.yaml in a directory and enforces unique
// scenario names across files (E005).
func LoadScenarioDir(dir string) ([]Scenario, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var all []Scenario
	seen := map[string]string{} // scenario name -> file that claimed it
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext != ".yml" && ext != ".yaml" {
			continue
		}
		path := filepath.Join(dir, e.Name())
		scs, err := LoadScenarioFile(path)
		if err != nil {
			return nil, err
		}
		for _, sc := range scs {
			if prev, dup := seen[sc.Name]; dup {
				return nil, fmt.Errorf("E005: duplicate scenario %q (%s and %s)", sc.Name, prev, path)
			}
			seen[sc.Name] = path
		}
		all = append(all, scs...)
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("%s: no scenario files (*.yml) found", dir)
	}
	return all, nil
}

// Registry-aware rules (E001–E003) arrive with `gokata lint` in 0.1.3.
func validateScenario(sc Scenario) error {
	if strings.TrimSpace(sc.Name) == "" {
		return fmt.Errorf("scenario name is required")
	}
	if len(sc.Steps) == 0 {
		return fmt.Errorf("scenario %q has no steps", sc.Name)
	}
	for _, group := range []struct {
		name  string
		steps []Step
	}{
		{"steps", sc.Steps},
		{"before", sc.Before},
		{"after", sc.After},
		{"defer", sc.Defer},
	} {
		for i, st := range group.steps {
			if st.Endpoint == "" || st.Service == "" || st.Condition == "" {
				return fmt.Errorf("scenario %q: %s[%d] needs endpoint, service and condition", sc.Name, group.name, i)
			}
		}
	}
	return nil
}
