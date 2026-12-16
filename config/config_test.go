package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gokata.yml")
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
	if c.BaseURL != defaults().BaseURL {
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
	if c.BaseURL == "" || c.Timeout == "" {
		t.Errorf("defaults incomplete: %+v", c)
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
