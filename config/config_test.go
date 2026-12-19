package config

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

func TestLoadOrDefaultMissingFile(t *testing.T) {
	c, err := LoadOrDefault(filepath.Join(t.TempDir(), "nope.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if c.BaseURL != "" || c.Timeout != defaults().Timeout {
		t.Errorf("defaults not returned: %+v", c)
	}
}

func TestOwnershipOptions(t *testing.T) {
	c, err := Load(write(t, "events:\n  owner: runner\ndata:\n  source: hooks\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Events.Owner != "runner" || c.Data.Source != "hooks" {
		t.Errorf("options = %+v %+v", c.Events, c.Data)
	}
	c, err = Load(write(t, "authoring:\n  source: go\n"))
	if err != nil || c.Authoring.Source != "go" {
		t.Errorf("authoring.source = %q, %v", c.Authoring.Source, err)
	}
	for _, body := range []string{
		"events:\n  owner: other\n", "data:\n  source: other\n", "authoring:\n  source: other\n",
	} {
		if _, err := Load(write(t, body)); err == nil {
			t.Errorf("invalid option accepted: %q", body)
		}
	}
}

func TestLoadDefaultsWhenMissing(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "nope.yml"))
	if err == nil {
		t.Fatal("expected an error for a missing explicit path")
	}
	c, err = Load("")
	if err != nil {
		t.Fatalf("search load: %v", err)
	}
	if c.Timeout != "30s" || !c.HTTPLogEnabled() || c.TLSClientConfig() != nil {
		t.Errorf("defaults incomplete: %+v", c)
	}
	if c.HTTPLog != nil || c.RetryJitter != nil {
		t.Errorf("unset pointers should stay nil: %+v", c)
	}
}

func TestLoadAndValidate(t *testing.T) {
	path := write(t, `
suite: checkout
base_url: https://api.example.com
timeout: 10s
retry: 2
run_context: stage
labels:
  stage:  {enum: [sit, uat]}
  ticket: {pattern: "^[A-Z]+-[0-9]+$"}
`)
	c, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if c.Suite != "checkout" || c.BaseURL != "https://api.example.com" || c.Retry != 2 {
		t.Errorf("config = %+v", c)
	}
	if got := strings.Join(c.Namespaces(), ","); got != "stage,ticket" {
		t.Errorf("namespaces = %s", got)
	}
}

func TestInvalidPattern(t *testing.T) {
	_, err := Load(write(t, "labels:\n  stage: {pattern: \"[unclosed\"}\n"))
	if err == nil || !strings.Contains(err.Error(), "invalid pattern") {
		t.Fatalf("err = %v, want invalid pattern", err)
	}
}

func TestCheckLabels(t *testing.T) {
	c, err := Load(write(t, `
labels:
  stage:  {enum: [sit, uat]}
  ticket: {pattern: "^[A-Z]+-[0-9]+$"}
`))
	if err != nil {
		t.Fatal(err)
	}

	ok := c.CheckLabels(map[string][]string{"stage": {"sit"}, "ticket": {"PROJ-12"}})
	if len(ok) != 0 {
		t.Errorf("valid labels reported: %v", ok)
	}

	bad := c.CheckLabels(map[string][]string{
		"stage":  {"prod"},
		"ticket": {"nope"},
		"team":   {"x"},
	})
	if len(bad) != 3 {
		t.Fatalf("problems = %v, want 3", bad)
	}
	joined := strings.Join(bad, "\n")
	for _, want := range []string{`"prod" is not one of [sit uat]`, `"nope" does not match`, `unknown label namespace "team"`} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
}

func TestUnknownKeyIsRejected(t *testing.T) {
	_, err := Load(write(t, "suite: x\nlables:\n  stage: {enum: [sit]}\n"))
	if err == nil || !strings.Contains(err.Error(), "lables") {
		t.Fatalf("err = %v, want unknown-key error naming 'lables'", err)
	}
}

func TestExtraAndPluginsPassThrough(t *testing.T) {
	c, err := Load(write(t, `
suite: x
extra:
  team_contact: qa@example.com
plugins:
  store: {type: filesystem, path: ./reports}
`))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if c.Extra["team_contact"] != "qa@example.com" {
		t.Errorf("extra = %v", c.Extra)
	}
	if c.Plugins["store"]["type"] != "filesystem" {
		t.Errorf("plugins = %v", c.Plugins)
	}
}

func TestNoNamespacesSkipChecks(t *testing.T) {
	c, err := Load(write(t, "suite: bare\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.CheckLabels(map[string][]string{"anything": {"x"}}); len(got) != 0 {
		t.Errorf("problems = %v, want none", got)
	}
}

func TestClientOptions(t *testing.T) {
	c, err := Load(write(t, `
base_url: https://api.example.com
service_base_urls:
  auth: https://auth.example.com
  products: https://products.example.com/api
retry: 2
retry_base: 100ms
retry_max_delay: 2s
retry_jitter: 0.25
http_log: false
max_body_bytes: 1024
cookies: true
proxy: http://proxy.example:8080
tls:
  insecure_skip_verify: true
`))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if c.RetryBase != "100ms" || c.RetryMaxDelay != "2s" {
		t.Errorf("retry durations = %q %q", c.RetryBase, c.RetryMaxDelay)
	}
	if c.RetryJitter == nil || *c.RetryJitter != 0.25 {
		t.Errorf("retry_jitter = %v", c.RetryJitter)
	}
	if c.HTTPLog == nil || *c.HTTPLog || c.HTTPLogEnabled() {
		t.Errorf("http_log = %v, enabled=%v", c.HTTPLog, c.HTTPLogEnabled())
	}
	if c.MaxBodyBytes != 1024 || !c.Cookies || c.Proxy != "http://proxy.example:8080" {
		t.Errorf("client fields = %+v", c)
	}
	if c.ServiceBaseURLs["auth"] != "https://auth.example.com" ||
		c.ServiceBaseURLs["products"] != "https://products.example.com/api" {
		t.Errorf("service_base_urls = %v", c.ServiceBaseURLs)
	}
	tlsConfig := c.TLSClientConfig()
	if tlsConfig == nil || !tlsConfig.InsecureSkipVerify {
		t.Fatalf("tls config = %+v", tlsConfig)
	}
	tlsConfig.InsecureSkipVerify = false
	if !c.TLSClientConfig().InsecureSkipVerify {
		t.Error("TLSClientConfig must return a clone")
	}
}

func TestClientBooleanAndZeroPointers(t *testing.T) {
	c, err := Load(write(t, "http_log: false\nretry_jitter: 0\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPLog == nil || c.HTTPLogEnabled() {
		t.Errorf("explicit http_log false lost: %v", c.HTTPLog)
	}
	if c.RetryJitter == nil || *c.RetryJitter != 0 {
		t.Errorf("explicit retry_jitter 0 lost: %v", c.RetryJitter)
	}

	c, err = Load(write(t, "http_log: true\n"))
	if err != nil || !c.HTTPLogEnabled() {
		t.Errorf("http_log true = %v, %v", c.HTTPLog, err)
	}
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
		{"empty service name", "service_base_urls:\n  \"\": https://api.example.com\n", "service name"},
		{"service name whitespace", "service_base_urls:\n  \" auth \": https://api.example.com\n", "surrounding whitespace"},
		{"empty service url", "service_base_urls:\n  auth: \"\"\n", "service_base_urls.auth"},
		{"bad service url", "service_base_urls:\n  auth: /auth\n", "service_base_urls.auth"},
		{"bad proxy scheme", "proxy: ftp://proxy.example:8080\n", "proxy"},
		{"proxy without scheme", "proxy: proxy.example:8080\n", "proxy"},
		{"cert without key", "tls:\n  cert_file: client.pem\n", "tls.cert_file"},
		{"missing ca file", "tls:\n  ca_file: missing-ca.pem\n", "tls.ca_file"},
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

func TestTLSConfigLoadsFilesRelativeToConfig(t *testing.T) {
	dir := t.TempDir()
	certDir := filepath.Join(dir, "certs")
	if err := os.MkdirAll(certDir, 0755); err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM := testCertificate(t)
	certPath := filepath.Join(certDir, "client.pem")
	keyPath := filepath.Join(certDir, "client.key")
	if err := os.WriteFile(certPath, certPEM, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, keyPEM, 0600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(writeIn(t, dir, `
tls:
  ca_file: certs/client.pem
  cert_file: certs/client.pem
  key_file: certs/client.key
`))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	tlsConfig := cfg.TLSClientConfig()
	if tlsConfig == nil || tlsConfig.RootCAs == nil || len(tlsConfig.Certificates) != 1 {
		t.Errorf("tls config = %+v", tlsConfig)
	}
}

func TestTLSConfigRejectsInvalidPEM(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bad.pem"), []byte("not a certificate"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(writeIn(t, dir, "tls:\n  ca_file: bad.pem\n"))
	if err == nil || !strings.Contains(err.Error(), "no certificates") {
		t.Fatalf("err = %v, want invalid PEM error", err)
	}
}

func testCertificate(t *testing.T) ([]byte, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "gokata-test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return certPEM, keyPEM
}
