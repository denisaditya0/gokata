package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuthValidate(t *testing.T) {
	cases := []struct {
		name string
		auth Auth
		ok   bool
	}{
		{"ambient", Auth{}, true},
		{"ssh key", Auth{SSHKeyFile: "/k"}, true},
		{"token file", Auth{TokenFile: "/t"}, true},
		{"token env", Auth{TokenEnv: "TOKEN"}, true},
		{"both tokens", Auth{TokenFile: "/t", TokenEnv: "TOKEN"}, false},
		{"ssh and token", Auth{SSHKeyFile: "/k", TokenFile: "/t"}, false},
		{"username with ssh", Auth{SSHKeyFile: "/k", Username: "u"}, false},
	}
	for _, tc := range cases {
		err := tc.auth.Validate()
		if tc.ok && err != nil {
			t.Errorf("%s: unexpected error: %v", tc.name, err)
		}
		if !tc.ok && err == nil {
			t.Errorf("%s: expected an error", tc.name)
		}
	}
}

func TestAuthEnvSSHKey(t *testing.T) {
	env, err := Auth{SSHKeyFile: "/run/secrets/my key"}.env("/bin/gokata")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(env, "\n")
	if !strings.Contains(joined, "GIT_SSH_COMMAND=ssh -i '/run/secrets/my key'") {
		t.Errorf("env = %q", joined)
	}
	if !strings.Contains(joined, "IdentitiesOnly=yes") || !strings.Contains(joined, "BatchMode=yes") {
		t.Errorf("ssh options missing: %q", joined)
	}
}

func TestAuthEnvToken(t *testing.T) {
	env, err := Auth{TokenFile: "/run/secrets/token", Username: "oauth2"}.env("/bin/gokata")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(env, "\n")
	for _, want := range []string{
		"GIT_ASKPASS=/bin/gokata",
		"GIT_ASKPASS_REQUIRE=force",
		"GOKATA_GIT_USERNAME=oauth2",
		"GOKATA_GIT_TOKEN_FILE=/run/secrets/token",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("env missing %q: %q", want, joined)
		}
	}
}

func TestAuthEnvTokenNeedsBinary(t *testing.T) {
	if _, err := (Auth{TokenFile: "/t"}).env(""); err == nil {
		t.Error("token auth without a binary path must fail")
	}
}

func TestAskpassReadsTokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("ghp_secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOKATA_GIT_TOKEN_FILE", path)
	value, err := Askpass("Password for 'https://github.com': ")
	if err != nil || value != "ghp_secret" {
		t.Errorf("askpass = %q, %v", value, err)
	}
}

func TestAskpassReadsTokenEnv(t *testing.T) {
	t.Setenv("GOKATA_GIT_TOKEN_FILE", "")
	t.Setenv("GOKATA_GIT_TOKEN_ENV", "CORE_TOKEN")
	t.Setenv("CORE_TOKEN", "glpat_x")
	value, err := Askpass("Password for 'https://git.example.com': ")
	if err != nil || value != "glpat_x" {
		t.Errorf("askpass = %q, %v", value, err)
	}
}

func TestAskpassAnswersUsername(t *testing.T) {
	value, err := Askpass("Username for 'https://github.com': ")
	if err != nil || value != DefaultGitUsername {
		t.Errorf("username = %q, %v", value, err)
	}
	t.Setenv("GOKATA_GIT_USERNAME", "oauth2")
	value, err = Askpass("Username for 'https://github.com': ")
	if err != nil || value != "oauth2" {
		t.Errorf("configured username = %q, %v", value, err)
	}
}

func TestAskpassWithoutTokenReportsOnlyThePrompt(t *testing.T) {
	t.Setenv("GOKATA_GIT_TOKEN_FILE", "")
	t.Setenv("GOKATA_GIT_TOKEN_ENV", "")
	_, err := Askpass("Password for 'https://github.com': ")
	if err == nil {
		t.Fatal("missing token must be an error")
	}
	if strings.Contains(err.Error(), "ghp") {
		t.Errorf("error leaks a token: %v", err)
	}
}

func TestHasCredentials(t *testing.T) {
	for _, value := range []string{
		"https://user:pass@host/org/suite.git",
		"https://host/org/suite.git?token=x",
		"https://host/org/suite.git?private_token=x",
	} {
		if !HasCredentials(value) {
			t.Errorf("HasCredentials(%q) = false", value)
		}
	}
	for _, value := range []string{
		"https://host/org/suite.git",
		"https://host/org/suite.git?ref=main",
		"git@host:org/suite.git",
		"/var/lib/suites/core",
	} {
		if HasCredentials(value) {
			t.Errorf("HasCredentials(%q) = true", value)
		}
	}
}
