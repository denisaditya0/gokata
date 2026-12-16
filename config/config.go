// Package config loads the client configuration (gokata.yml): runtime settings
// and the label namespaces that lint validates (DESIGN.md §2.4, D9).
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

type LabelRule struct {
	Enum    []string `yaml:"enum"`
	Pattern string   `yaml:"pattern"`
}

// EventsConfig selects who writes suite boundaries and merges parallel events.
// Empty means runner-owned when launched by gokata; bare go test keeps hooks.
type EventsConfig struct {
	Owner string `yaml:"owner"` // runner | hooks
}

// DataConfig selects fixture loading. "auto" loads from tests/data on first use;
// "hooks" keeps the older client-hook behavior.
type DataConfig struct {
	Source string `yaml:"source"` // auto | hooks
}

// AuthoringConfig selects where scenarios are authored. Go mode derives the
// suite model from RunScenarios registrations; no scenarios/*.yml is needed.
type AuthoringConfig struct {
	Source string `yaml:"source"` // yaml | go
}

type Config struct {
	Suite      string               `yaml:"suite"`
	BaseURL    string               `yaml:"base_url"`
	Timeout    string               `yaml:"timeout"`
	Retry      int                  `yaml:"retry"`
	RunContext string               `yaml:"run_context"`
	Labels     map[string]LabelRule `yaml:"labels"`
	Events     EventsConfig         `yaml:"events"`
	Data       DataConfig           `yaml:"data"`
	Authoring  AuthoringConfig      `yaml:"authoring"`

	// Extension points: typo'd keys fail loudly, but a client can still carry
	// its own data here instead of asking for a framework field.
	Extra   map[string]any            `yaml:"extra"`
	Plugins map[string]map[string]any `yaml:"plugins"`

	// Path is the file Load read, relative or absolute. Empty when defaults
	// were returned because no config file was found.
	Path string `yaml:"-"`
}

var candidateFiles = []string{"gokata.yml", "config.yaml"}

// Load reads path, or searches upward for gokata.yml / config.yaml when empty.
// A missing file is not an error: defaults are returned.
func Load(path string) (*Config, error) {
	if path == "" {
		found, err := find()
		if err != nil {
			return nil, err
		}
		path = found
	}
	c := defaults()
	if path == "" {
		return c, nil
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true) // a typo'd key is an error, not silently ignored
	if err := dec.Decode(c); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	c.Path = path
	return c, nil
}

// LoadOrDefault reads path when present, otherwise returns defaults. Unlike
// Load, a missing explicit path is not an error; callers with a known root can
// use it without falling back to the process CWD.
func LoadOrDefault(path string) (*Config, error) {
	if path == "" {
		return Load("")
	}
	if _, err := os.Stat(path); err != nil {
		return defaults(), nil
	}
	return Load(path)
}

func defaults() *Config {
	return &Config{
		BaseURL: "http://localhost:8080",
		Timeout: "30s",
	}
}

func find() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		for _, name := range candidateFiles {
			path := filepath.Join(dir, name)
			if _, err := os.Stat(path); err == nil {
				return path, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
}

// Validate compiles every label pattern once and reports the first bad one.
func (c *Config) Validate() error {
	switch c.Events.Owner {
	case "", "runner", "hooks":
	default:
		return fmt.Errorf("events.owner must be runner or hooks")
	}
	switch c.Data.Source {
	case "", "auto", "hooks":
	default:
		return fmt.Errorf("data.source must be auto or hooks")
	}
	switch c.Authoring.Source {
	case "", "yaml", "go":
	default:
		return fmt.Errorf("authoring.source must be yaml or go")
	}
	for _, ns := range c.Namespaces() {
		rule := c.Labels[ns]
		if rule.Pattern == "" {
			continue
		}
		if _, err := regexp.Compile(rule.Pattern); err != nil {
			return fmt.Errorf("labels.%s: invalid pattern: %w", ns, err)
		}
	}
	return nil
}

// Namespaces returns the declared namespaces in sorted order.
func (c *Config) Namespaces() []string {
	out := make([]string, 0, len(c.Labels))
	for ns := range c.Labels {
		out = append(out, ns)
	}
	sort.Strings(out)
	return out
}

// CheckLabels returns one message per violation: unknown namespace, or value
// that fails its enum / pattern. No declared namespaces means no checks.
func (c *Config) CheckLabels(labels map[string][]string) []string {
	if len(c.Labels) == 0 {
		return nil
	}
	var problems []string
	for _, ns := range sortedKeys(labels) {
		rule, ok := c.Labels[ns]
		if !ok {
			problems = append(problems, fmt.Sprintf(
				"unknown label namespace %q; declared: %s", ns, strings.Join(c.Namespaces(), ", ")))
			continue
		}
		for _, v := range labels[ns] {
			if msg := checkValue(ns, rule, v); msg != "" {
				problems = append(problems, msg)
			}
		}
	}
	return problems
}

func checkValue(ns string, rule LabelRule, v string) string {
	switch {
	case len(rule.Enum) > 0:
		for _, allowed := range rule.Enum {
			if v == allowed {
				return ""
			}
		}
		return fmt.Sprintf("labels.%s: %q is not one of [%s]", ns, v, strings.Join(rule.Enum, " "))
	case rule.Pattern != "":
		re, err := regexp.Compile(rule.Pattern)
		if err != nil {
			return ""
		}
		if !re.MatchString(v) {
			return fmt.Sprintf("labels.%s: %q does not match %s", ns, v, rule.Pattern)
		}
	}
	return ""
}

func sortedKeys(m map[string][]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
