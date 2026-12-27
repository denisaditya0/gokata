package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, body string) string {
	t.Helper()
	return writeIn(t, t.TempDir(), body)
}

func writeIn(t *testing.T, dir, body string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "gokata.yml")
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestClientOptionsValidation(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"negative retry", "retry: -1\n", "retry"},
		{"bad timeout", "timeout: 0s\n", "timeout"},
		{"bad retry base", "retry_base: nope\n", "retry_base"},
		{"zero retry max delay", "retry_max_delay: 0s\n", "retry_max_delay"},
		{"jitter too high", "retry_jitter: 1.1\n", "retry_jitter"},
		{"jitter negative", "retry_jitter: -0.1\n", "retry_jitter"},
		{"negative body cap", "max_body_bytes: -1\n", "max_body_bytes"},
		{"relative base url", "base_url: /api\n", "base_url"},
		{"bad base scheme", "base_url: ftp://api.example.com\n", "base_url"},
		{"base url credentials", "base_url: http://user:pass@api.example.com\n", "base_url"},
		{"empty service name", "service_base_urls:\n  \"\": https://api.example.com\n", "serv"},
		{"whitespace service name", "service_base_urls:\n  \" billing \": https://api.example.com\n", "surrounding whitespace"},
		{"bad service base scheme", "service_base_urls:\n  billing: ftp://api.example.com\n", "absolute http(s) URL"},
		{"negative max open", "database:\n  b:\n    driver: p\n    dsn: d\n    max_open_conns: -1\n", "max_open_conns"},
		{"negative max idle", "database:\n  b:\n    driver: p\n    dsn: d\n    max_idle_conns: -1\n", "max_idle_conns"},
		{"bad lifetime", "database:\n  b:\n    driver: p\n    dsn: d\n    conn_max_lifetime: nope\n", "conn_max_lifetime"},
		{"bad idle time", "database:\n  b:\n    driver: p\n    dsn: d\n    conn_max_idle_time: nope\n", "conn_max_idle_time"},
		{"bad ping timeout", "database:\n  b:\n    driver: p\n    dsn: d\n    ping_timeout: nope\n", "ping_timeout"},
		{"negative http transport max idle", "http_transport:\n  max_idle_conns: -1\n", "max_idle_conns"},
		{"negative http transport max idle per host", "http_transport:\n  max_idle_conns_per_host: -1\n", "max_idle_conns_per_host"},
		{"bad http transport idle timeout", "http_transport:\n  idle_conn_timeout: nope\n", "idle_conn_timeout"},
		{"bad http transport tls timeout", "http_transport:\n  tls_handshake_timeout: nope\n", "tls_handshake_timeout"},
		{"bad http transport continue timeout", "http_transport:\n  expect_continue_timeout: nope\n", "expect_continue_timeout"},
		{"missing service host name", "service_hosts:\n  - base_url: https://api.example.com\n", "name is required"},
		{"whitespace service host name", "service_hosts:\n  - name: \" billing \"\n    base_url: https://api.example.com\n", "surrounding whitespace"},
		{"missing service host base_url", "service_hosts:\n  - name: api\n", "base_url is required"},
		{"bad service host timeout", "service_hosts:\n  - name: api\n    base_url: https://api.example.com\n    timeout: nope\n", "timeout"},
		{"relative service host base_url", "service_hosts:\n  - name: api\n    base_url: /api\n", "base_url"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(write(t, tc.body))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestClientOptionsDefaults(t *testing.T) {
	c, err := Load(write(t, ""))
	if err != nil || c == nil {
		t.Fatalf("load: %v", err)
	}
	if c.BaseURL != "" {
		t.Errorf("default base_url = %q, want empty", c.BaseURL)
	}
	if c.Timeout != "30s" {
		t.Errorf("default timeout = %q, want 30s", c.Timeout)
	}
	if c.Retry != 0 {
		t.Errorf("default retry = %d, want 0", c.Retry)
	}
	if c.RetryBase != "" {
		t.Errorf("default retry_base = %q, want empty", c.RetryBase)
	}
	if c.RetryMaxDelay != "" {
		t.Errorf("default retry_max_delay = %q, want empty", c.RetryMaxDelay)
	}
	if c.RetryJitter != nil {
		t.Errorf("default retry_jitter = %v, want nil", c.RetryJitter)
	}
	if !c.HTTPLogEnabled() {
		t.Errorf("default http_log enabled = false, want true")
	}
	if c.RetryJitter != nil {
		t.Errorf("default retry_jitter = %v, want nil", c.RetryJitter)
	}
	if c.MaxBodyBytes != 0 {
		t.Errorf("default max_body_bytes = %d, want 0", c.MaxBodyBytes)
	}
	if c.Cookies {
		t.Errorf("default cookies = true, want false")
	}
	if c.Proxy != "" {
		t.Errorf("default proxy = %q, want empty", c.Proxy)
	}
	if c.TLS.CAFile != "" || c.TLS.CertFile != "" || c.TLS.KeyFile != "" {
		t.Errorf("default tls = %+v, want empty", c.TLS)
	}
	if len(c.ServiceBaseURLs) != 0 {
		t.Errorf("default service_base_urls = %v, want empty", c.ServiceBaseURLs)
	}
	if len(c.ServiceHosts) != 0 {
		t.Errorf("default service_hosts = %v, want empty", c.ServiceHosts)
	}
	if len(c.Database) != 0 {
		t.Errorf("default database = %v, want empty", c.Database)
	}
	if c.HTTPTransport.MaxIdleConns != 0 || c.HTTPTransport.IdleConnTimeout != "" || c.HTTPTransport.TLSHandshakeTimeout != "" || c.HTTPTransport.ExpectContinueTimeout != "" || c.HTTPTransport.MaxIdleConnsPerHost != 0 {
		t.Errorf("default http_transport = %+v, want empty", c.HTTPTransport)
	}
	if c.RunContext != "" {
		t.Errorf("default run_context = %q, want empty", c.RunContext)
	}
	if len(c.Labels) != 0 {
		t.Errorf("default labels = %v, want empty", c.Labels)
	}
	if c.Events.Owner != "" {
		t.Errorf("default events = %+v, want empty", c.Events)
	}
	if c.Data.Source != "" {
		t.Errorf("default data = %+v, want empty", c.Data)
	}
	if c.Authoring.Source != "" {
		t.Errorf("default author = %+v, want empty", c.Authoring)
	}
}

func TestClientOptionsExplicit(t *testing.T) {
	c, err := Load(write(t, `
base_url: https://api.example.com
timeout: 60s
retry: 3
retry_base: 500ms
retry_max_delay: 10s
retry_jitter: 0.3
http_log: false
max_body_bytes: 1048576
cookies: true
proxy: http://proxy.example.com:8080
service_base_urls:
  billing: https://billing.example.com
  orders: https://orders.example.com
run_context: staging
labels:
  env:
    enum: [staging, production]
events:
  owner: runner
data:
  source: auto
authoring:
  source: yaml
`))
	if err != nil || c == nil {
		t.Fatalf("load: %v", err)
	}
	if c.BaseURL != "https://api.example.com" {
		t.Errorf("base_url = %q, want https://api.example.com", c.BaseURL)
	}
	if c.Timeout != "60s" {
		t.Errorf("timeout = %q, want 60s", c.Timeout)
	}
	if c.Retry != 3 {
		t.Errorf("retry = %d, want 3", c.Retry)
	}
	if c.RetryBase != "500ms" {
		t.Errorf("retry_base = %q, want 500ms", c.RetryBase)
	}
	if c.RetryMaxDelay != "10s" {
		t.Errorf("retry_max_delay = %q, want 10s", c.RetryMaxDelay)
	}
	if c.RetryJitter == nil || *c.RetryJitter != 0.3 {
		t.Errorf("retry_jitter = %v, want 0.3", c.RetryJitter)
	}
	if c.HTTPLogEnabled() {
		t.Errorf("http_log enabled = true, want false")
	}
	if c.MaxBodyBytes != 1048576 {
		t.Errorf("max_body_bytes = %d, want 1048576", c.MaxBodyBytes)
	}
	if !c.Cookies {
		t.Errorf("cookies = false, want true")
	}
	if c.Proxy != "http://proxy.example.com:8080" {
		t.Errorf("proxy = %q, want http://proxy.example.com:8080", c.Proxy)
	}
	if len(c.ServiceBaseURLs) != 2 {
		t.Errorf("service_base_urls = %d, want 2", len(c.ServiceBaseURLs))
	}
	if c.ServiceBaseURLs["billing"] != "https://billing.example.com" || c.ServiceBaseURLs["orders"] != "https://orders.example.com" {
		t.Errorf("service_base_urls = %+v", c.ServiceBaseURLs)
	}
	if c.RunContext != "staging" {
		t.Errorf("run_context = %q, want staging", c.RunContext)
	}
	if len(c.Labels) != 1 {
		t.Errorf("labels = %d, want 1", len(c.Labels))
	}
	if c.Labels["env"].Enum[0] != "staging" || c.Labels["env"].Enum[1] != "production" {
		t.Errorf("labels = %+v", c.Labels)
	}
	if c.Events.Owner != "runner" {
		t.Errorf("events = %+v, want owner=runner", c.Events)
	}
	if c.Data.Source != "auto" {
		t.Errorf("data = %+v, want source=auto", c.Data)
	}
	if c.Authoring.Source != "yaml" {
		t.Errorf("authoring = %+v, want source=yaml", c.Authoring)
	}
}

func TestClientOptionsMerge(t *testing.T) {
	c, err := Load(write(t, `
base_url: https://file.example.com
timeout: 45s
retry: 2
service_base_urls:
  billing: https://file-billing.example.com
database:
  billing:
    driver: postgres
    dsn: postgres://file:pass@db.example.com/billing
http_transport:
  max_idle_conns: 20
`))
	if err != nil || c == nil {
		t.Fatalf("load: %v", err)
	}
	if c.BaseURL != "https://file.example.com" {
		t.Errorf("base_url = %q, want https://file.example.com", c.BaseURL)
	}
	if c.Timeout != "45s" {
		t.Errorf("timeout = %q, want 45s", c.Timeout)
	}
	if c.Retry != 2 {
		t.Errorf("retry = %d, want 2", c.Retry)
	}
	if len(c.ServiceBaseURLs) != 1 {
		t.Errorf("service_base_urls = %d, want 1", len(c.ServiceBaseURLs))
	}
	if c.ServiceBaseURLs["billing"] != "https://file-billing.example.com" {
		t.Errorf("service_base_urls = %+v", c.ServiceBaseURLs)
	}
	if len(c.Database) != 1 {
		t.Errorf("database = %d, want 1", len(c.Database))
	}
	if c.Database["billing"].Driver != "postgres" || c.Database["billing"].DSN != "postgres://file:pass@db.example.com/billing" {
		t.Errorf("database = %+v", c.Database)
	}
	if c.HTTPTransport.MaxIdleConns != 20 {
		t.Errorf("http_transport.max_idle_conns = %d, want 20", c.HTTPTransport.MaxIdleConns)
	}
}

func TestDatabaseConfig(t *testing.T) {
	cfg, err := Load(write(t, `
database:
  billing:
    driver: postgres
    dsn: postgres://user:pass@localhost:5432/billing
  orders:
    driver: sqlite
    dsn: file:orders.db
`))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(cfg.Database) != 2 {
		t.Fatalf("database entries = %d, want 2", len(cfg.Database))
	}
	if cfg.Database["billing"].Driver != "postgres" || cfg.Database["billing"].DSN != "postgres://user:pass@localhost:5432/billing" {
		t.Errorf("billing = %+v", cfg.Database["billing"])
	}
	if cfg.Database["orders"].Driver != "sqlite" {
		t.Errorf("orders = %+v", cfg.Database["orders"])
	}
}

func TestDatabaseConfigPoolOptions(t *testing.T) {
	cfg, err := Load(write(t, `
database:
  billing:
    driver: postgres
    dsn: postgres://localhost:5432/billing
    max_open_conns: 10
    max_idle_conns: 5
    conn_max_lifetime: 30m
    conn_max_idle_time: 5m
    ping_timeout: 3s
`))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	db := cfg.Database["billing"]
	if db.MaxOpenConns != 10 || db.MaxIdleConns != 5 {
		t.Errorf("pool = %+v", db)
	}
	if db.ConnMaxLifetime != "30m" || db.ConnMaxIdleTime != "5m" || db.PingTimeout != "3s" {
		t.Errorf("durations = %+v", db)
	}
}

func TestDatabaseConfigPoolValidation(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"negative max open", "database:\n  b:\n    driver: p\n    dsn: d\n    max_open_conns: -1\n", "max_open_conns"},
		{"negative max idle", "database:\n  b:\n    driver: p\n    dsn: d\n    max_idle_conns: -1\n", "max_idle_conns"},
		{"bad lifetime", "database:\n  b:\n    driver: p\n    dsn: d\n    conn_max_lifetime: nope\n", "conn_max_lifetime"},
		{"bad idle time", "database:\n  b:\n    driver: p\n    dsn: d\n    conn_max_idle_time: nope\n", "conn_max_idle_time"},
		{"bad ping timeout", "database:\n  b:\n    driver: p\n    dsn: d\n    ping_timeout: nope\n", "ping_timeout"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(write(t, tc.body))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestServiceHostConfig(t *testing.T) {
	cfg, err := Load(write(t, `
service_hosts:
  - name: billing-api
    base_url: https://billing.example.com
    timeout: 30s
    priority: 1
  - name: billing-api
    base_url: https://billing-backup.example.com
    timeout: 30s
    priority: 2
`))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(cfg.ServiceHosts) != 2 {
		t.Fatalf("service hosts = %d, want 2", len(cfg.ServiceHosts))
	}

	// Test GetServiceHost
	host := cfg.GetServiceHost("billing-api")
	if host == nil {
		t.Fatal("service host not found")
	}
	if host.BaseURL != "https://billing.example.com" || host.Timeout != "30s" || host.Priority != 1 {
		t.Errorf("primary host = %+v", host)
	}

	// Test GetServiceHosts
	hosts := cfg.GetServiceHosts("billing-api")
	if len(hosts) != 2 {
		t.Fatalf("service hosts for billing-api = %d, want 2", len(hosts))
	}
	if hosts[0].BaseURL != "https://billing.example.com" || hosts[1].BaseURL != "https://billing-backup.example.com" {
		t.Errorf("hosts = %+v", hosts)
	}
}

func TestServiceHostConfigValidation(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"missing name", "service_hosts:\n  - base_url: https://api.example.com\n", "name is required"},
		{"whitespace name", "service_hosts:\n  - name: \" billing \"\n    base_url: https://api.example.com\n", "surrounding whitespace"},
		{"missing base_url", "service_hosts:\n  - name: api\n", "base_url is required"},
		{"bad timeout", "service_hosts:\n  - name: api\n    base_url: https://api.example.com\n    timeout: nope\n", "timeout"},
		{"relative base_url", "service_hosts:\n  - name: api\n    base_url: /api\n", "base_url"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(write(t, tc.body))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}
