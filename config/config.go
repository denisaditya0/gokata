// Package config loads the client configuration (gokata.yml): runtime settings
// and the label namespaces that lint validates (DESIGN.md §2.4, D9).
package config

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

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

// TLSConfig configures the client transport. File paths are relative to the
// config file's directory when present.
type TLSConfig struct {
	CAFile             string `yaml:"ca_file"`
	CertFile           string `yaml:"cert_file"`
	KeyFile            string `yaml:"key_file"`
	InsecureSkipVerify bool   `yaml:"insecure_skip_verify"`
}

// DatabaseConfig configures one named SQL database connection.
type DatabaseConfig struct {
	Driver          string `yaml:"driver"`
	DSN             string `yaml:"dsn"`
	MaxOpenConns    int    `yaml:"max_open_conns"`
	MaxIdleConns    int    `yaml:"max_idle_conns"`
	ConnMaxLifetime string `yaml:"conn_max_lifetime"`
	ConnMaxIdleTime string `yaml:"conn_max_idle_time"`
	PingTimeout     string `yaml:"ping_timeout"`
}

// HTTPTransportConfig configures HTTP transport settings.
type HTTPTransportConfig struct {
	MaxIdleConns          int    `yaml:"max_idle_conns"`
	IdleConnTimeout       string `yaml:"idle_conn_timeout"`
	TLSHandshakeTimeout   string `yaml:"tls_handshake_timeout"`
	ExpectContinueTimeout string `yaml:"expect_continue_timeout"`
	MaxIdleConnsPerHost   int    `yaml:"max_idle_conns_per_host"`
}

// ServiceHostConfig configures a service with multiple hosts.
type ServiceHostConfig struct {
	Name     string `yaml:"name"`
	BaseURL  string `yaml:"base_url"`
	Timeout  string `yaml:"timeout"`
	Priority int    `yaml:"priority"` // Optional: for load balancing or failover
}

type Config struct {
	Suite           string                    `yaml:"suite"`
	BaseURL         string                    `yaml:"base_url"`
	Timeout         string                    `yaml:"timeout"`
	Retry           int                       `yaml:"retry"`
	RetryBase       string                    `yaml:"retry_base"`
	RetryMaxDelay   string                    `yaml:"retry_max_delay"`
	RetryJitter     *float64                  `yaml:"retry_jitter"`
	HTTPLog         *bool                     `yaml:"http_log"`
	MaxBodyBytes    int64                     `yaml:"max_body_bytes"`
	Cookies         bool                      `yaml:"cookies"`
	Proxy           string                    `yaml:"proxy"`
	TLS             TLSConfig                 `yaml:"tls"`
	ServiceBaseURLs map[string]string         `yaml:"service_base_urls"`
	ServiceHosts    []ServiceHostConfig       `yaml:"service_hosts"`
	Database        map[string]DatabaseConfig `yaml:"database"`
	HTTPTransport   HTTPTransportConfig       `yaml:"http_transport"`
	RunContext      string                    `yaml:"run_context"`
	Labels          map[string]LabelRule      `yaml:"labels"`
	Events          EventsConfig              `yaml:"events"`
	Data            DataConfig                `yaml:"data"`
	Authoring       AuthoringConfig           `yaml:"authoring"`

	// Extension points: typo'd keys fail loudly, but a client can still carry
	// its own data here instead of asking for a framework field.
	Extra   map[string]any            `yaml:"extra"`
	Plugins map[string]map[string]any `yaml:"plugins"`

	// Path is the file Load read, relative or absolute. Empty when defaults
	// were returned because no config file was found.
	Path string `yaml:"-"`

	tlsConfig *tls.Config
}

// Clone creates a deep copy of the Config.
func (c *Config) Clone() *Config {
	if c == nil {
		return nil
	}

	clone := &Config{
		Suite:         c.Suite,
		BaseURL:       c.BaseURL,
		Timeout:       c.Timeout,
		Retry:         c.Retry,
		RetryBase:     c.RetryBase,
		RetryMaxDelay: c.RetryMaxDelay,
		RunContext:    c.RunContext,
		Path:          c.Path,
		tlsConfig:     c.tlsConfig,
	}

	if c.RetryJitter != nil {
		clone.RetryJitter = new(float64)
		*clone.RetryJitter = *c.RetryJitter
	}

	if c.HTTPLog != nil {
		clone.HTTPLog = new(bool)
		*clone.HTTPLog = *c.HTTPLog
	}

	if c.MaxBodyBytes >= 0 {
		clone.MaxBodyBytes = c.MaxBodyBytes
	}

	clone.Cookies = c.Cookies
	clone.Proxy = c.Proxy

	// Copy TLS config
	clone.TLS = c.TLS

	// Copy maps
	if len(c.ServiceBaseURLs) > 0 {
		clone.ServiceBaseURLs = make(map[string]string)
		for k, v := range c.ServiceBaseURLs {
			clone.ServiceBaseURLs[k] = v
		}
	}

	if len(c.ServiceHosts) > 0 {
		clone.ServiceHosts = make([]ServiceHostConfig, len(c.ServiceHosts))
		copy(clone.ServiceHosts, c.ServiceHosts)
	}

	if len(c.Database) > 0 {
		clone.Database = make(map[string]DatabaseConfig)
		for k, v := range c.Database {
			clone.Database[k] = v
		}
	}

	// Copy HTTP transport config
	clone.HTTPTransport = c.HTTPTransport

	if len(c.Labels) > 0 {
		clone.Labels = make(map[string]LabelRule)
		for k, v := range c.Labels {
			clone.Labels[k] = v
		}
	}

	clone.Events = c.Events
	clone.Data = c.Data
	clone.Authoring = c.Authoring

	// Copy extension points
	if len(c.Extra) > 0 {
		clone.Extra = make(map[string]any)
		for k, v := range c.Extra {
			clone.Extra[k] = v
		}
	}

	if len(c.Plugins) > 0 {
		clone.Plugins = make(map[string]map[string]any)
		for k, v := range c.Plugins {
			clone.Plugins[k] = make(map[string]any)
			for nk, nv := range v {
				clone.Plugins[k][nk] = nv
			}
		}
	}

	return clone
}

// HTTPLogEnabled reports whether request/response console logs are enabled;
// omitted defaults to true.
func (c *Config) HTTPLogEnabled() bool {
	return c == nil || c.HTTPLog == nil || *c.HTTPLog
}

// TLSClientConfig returns a clone of the validated TLS config, or nil when no
// TLS options were configured.
func (c *Config) TLSClientConfig() *tls.Config {
	if c == nil || c.tlsConfig == nil {
		return nil
	}
	return c.tlsConfig.Clone()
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
	c.Path = path
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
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

// Validate compiles every label pattern once and reports the first bad
// setting. TLS files are read relative to the config file's directory.
func (c *Config) Validate() error {
	c.tlsConfig = nil
	if c.Retry < 0 {
		return fmt.Errorf("retry must be non-negative")
	}
	if err := validateDuration("timeout", c.Timeout); err != nil {
		return err
	}
	if err := validateDuration("retry_base", c.RetryBase); err != nil {
		return err
	}
	if err := validateDuration("retry_max_delay", c.RetryMaxDelay); err != nil {
		return err
	}
	if c.RetryJitter != nil && (math.IsNaN(*c.RetryJitter) || *c.RetryJitter < 0 || *c.RetryJitter > 1) {
		return fmt.Errorf("retry_jitter must be between 0 and 1")
	}
	if c.MaxBodyBytes < 0 {
		return fmt.Errorf("max_body_bytes must be non-negative")
	}
	if err := validateBaseURL("base_url", c.BaseURL); err != nil {
		return err
	}
	for _, name := range sortedStringKeys(c.ServiceBaseURLs) {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("service_base_urls: service name is required")
		}
		if strings.TrimSpace(name) != name {
			return fmt.Errorf("service_base_urls: service name %q must not have surrounding whitespace", name)
		}
		if strings.TrimSpace(c.ServiceBaseURLs[name]) == "" {
			return fmt.Errorf("service_base_urls.%s must be an absolute http(s) URL", name)
		}
		if err := validateBaseURL("service_base_urls."+name, c.ServiceBaseURLs[name]); err != nil {
			return err
		}
	}
	for _, name := range sortedStringKeysMapDB(c.Database) {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("database: name is required")
		}
		if strings.TrimSpace(name) != name {
			return fmt.Errorf("database: name %q must not have surrounding whitespace", name)
		}
		db := c.Database[name]
		if strings.TrimSpace(db.Driver) == "" {
			return fmt.Errorf("database.%s.driver is required", name)
		}
		if strings.TrimSpace(db.DSN) == "" {
			return fmt.Errorf("database.%s.dsn is required", name)
		}
		if db.MaxOpenConns < 0 {
			return fmt.Errorf("database.%s.max_open_conns must be non-negative", name)
		}
		if db.MaxIdleConns < 0 {
			return fmt.Errorf("database.%s.max_idle_conns must be non-negative", name)
		}
		if err := validateDuration("database."+name+".conn_max_lifetime", db.ConnMaxLifetime); err != nil {
			return err
		}
		if err := validateDuration("database."+name+".conn_max_idle_time", db.ConnMaxIdleTime); err != nil {
			return err
		}
		if err := validateDuration("database."+name+".ping_timeout", db.PingTimeout); err != nil {
			return err
		}
	}
	// Validate service hosts
	for _, host := range c.ServiceHosts {
		if strings.TrimSpace(host.Name) == "" {
			return fmt.Errorf("service_hosts: name is required")
		}
		if strings.TrimSpace(host.Name) != host.Name {
			return fmt.Errorf("service_hosts: name %q must not have surrounding whitespace", host.Name)
		}
		if strings.TrimSpace(host.BaseURL) == "" {
			return fmt.Errorf("service_hosts.%s.base_url is required", host.Name)
		}
		if err := validateBaseURL("service_hosts."+host.Name+".base_url", host.BaseURL); err != nil {
			return err
		}
		if err := validateDuration("service_hosts."+host.Name+".timeout", host.Timeout); err != nil {
			return err
		}
		if host.Priority < 0 {
			return fmt.Errorf("service_hosts.%s.priority must be non-negative", host.Name)
		}
	}
	if err := validateProxy(c.Proxy); err != nil {
		return err
	}
	if err := validateDuration("http_transport.idle_conn_timeout", c.HTTPTransport.IdleConnTimeout); err != nil {
		return err
	}
	if err := validateDuration("http_transport.tls_handshake_timeout", c.HTTPTransport.TLSHandshakeTimeout); err != nil {
		return err
	}
	if err := validateDuration("http_transport.expect_continue_timeout", c.HTTPTransport.ExpectContinueTimeout); err != nil {
		return err
	}
	if c.HTTPTransport.MaxIdleConns < 0 {
		return fmt.Errorf("http_transport.max_idle_conns must be non-negative")
	}
	if c.HTTPTransport.MaxIdleConnsPerHost < 0 {
		return fmt.Errorf("http_transport.max_idle_conns_per_host must be non-negative")
	}
	tlsConfig, err := buildTLSConfig(c.TLS, filepath.Dir(c.Path))
	if err != nil {
		return err
	}
	c.tlsConfig = tlsConfig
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

func validateDuration(field, value string) error {
	if value == "" {
		return nil
	}
	d, err := time.ParseDuration(value)
	if err != nil || d <= 0 {
		return fmt.Errorf("%s must be a positive duration (got %q)", field, value)
	}
	return nil
}

func validateBaseURL(field, value string) error {
	if value == "" {
		return nil
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return fmt.Errorf("%s must be an absolute http(s) URL", field)
	}
	if parsed.User != nil {
		return fmt.Errorf("%s must not contain credentials", field)
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("%s must not contain a query or fragment", field)
	}
	return nil
}

func validateProxy(value string) error {
	if value == "" {
		return nil
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Hostname() == "" {
		return fmt.Errorf("proxy must be an absolute proxy URL (http, https, socks5 or socks5h)")
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		return fmt.Errorf("proxy scheme must be http, https, socks5 or socks5h")
	}
	return nil
}

func buildTLSConfig(cfg TLSConfig, baseDir string) (*tls.Config, error) {
	if cfg == (TLSConfig{}) {
		return nil, nil
	}
	if (cfg.CertFile == "") != (cfg.KeyFile == "") {
		return nil, fmt.Errorf("tls.cert_file and tls.key_file must be set together")
	}
	config := &tls.Config{InsecureSkipVerify: cfg.InsecureSkipVerify} //nolint:gosec // explicit client config
	if cfg.CAFile != "" {
		raw, err := os.ReadFile(resolveConfigPath(baseDir, cfg.CAFile))
		if err != nil {
			return nil, fmt.Errorf("tls.ca_file: %w", err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(raw) {
			return nil, fmt.Errorf("tls.ca_file: no certificates found")
		}
		config.RootCAs = pool
	}
	if cfg.CertFile != "" {
		cert, err := tls.LoadX509KeyPair(
			resolveConfigPath(baseDir, cfg.CertFile),
			resolveConfigPath(baseDir, cfg.KeyFile),
		)
		if err != nil {
			return nil, fmt.Errorf("tls.cert_file/key_file: %w", err)
		}
		config.Certificates = []tls.Certificate{cert}
	}
	return config, nil
}

func resolveConfigPath(baseDir, path string) string {
	if path == "" || filepath.IsAbs(path) || baseDir == "" || baseDir == "." {
		return path
	}
	return filepath.Join(baseDir, path)
}

func sortedStringKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func sortedStringKeysMapDB(m map[string]DatabaseConfig) []string {
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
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

// ginkgoLabelRe is the charset Ginkgo accepts for a label: no spaces or
// commas, so a value survives --label-filter unchanged.
var ginkgoLabelRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]*$`)

func checkValue(ns string, rule LabelRule, v string) string {
	if !ginkgoLabelRe.MatchString(v) {
		return fmt.Sprintf("labels.%s: %q is not a valid Ginkgo label (use [a-zA-Z0-9_-], no spaces or commas)", ns, v)
	}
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

// GetServiceHost returns the service host configuration by name.
// Returns nil if not found.
func (c *Config) GetServiceHost(name string) *ServiceHostConfig {
	for i := range c.ServiceHosts {
		if c.ServiceHosts[i].Name == name {
			return &c.ServiceHosts[i]
		}
	}
	return nil
}

// GetServiceHosts returns all service hosts for a given name.
// Returns empty slice if none found.
func (c *Config) GetServiceHosts(name string) []ServiceHostConfig {
	var hosts []ServiceHostConfig
	for i := range c.ServiceHosts {
		if c.ServiceHosts[i].Name == name {
			hosts = append(hosts, c.ServiceHosts[i])
		}
	}
	return hosts
}
