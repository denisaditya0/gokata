package workspace

import (
	"fmt"
	"net/url"
	"os"
	"strings"
)

// Auth tells git how to reach a repository. The zero value uses the ambient ssh
// agent, credential helper or ssh config.
type Auth struct {
	SSHKeyFile string
	TokenFile  string
	TokenEnv   string
	Username   string
}

// DefaultGitUsername is sent with token auth when none is configured; GitHub
// accepts it for fine-grained tokens and app installations.
const DefaultGitUsername = "x-access-token"

// Validate rejects conflicting or incomplete settings.
func (a Auth) Validate() error {
	if a.SSHKeyFile != "" && (a.TokenFile != "" || a.TokenEnv != "") {
		return fmt.Errorf("auth: set ssh_key_file or token auth, not both")
	}
	if a.TokenFile != "" && a.TokenEnv != "" {
		return fmt.Errorf("auth: set token_file or token_env, not both")
	}
	if a.Username != "" && a.SSHKeyFile != "" {
		return fmt.Errorf("auth: username applies to token auth only")
	}
	return nil
}

func (a Auth) usesToken() bool { return a.TokenFile != "" || a.TokenEnv != "" }

func (a Auth) username() string {
	if a.Username != "" {
		return a.Username
	}
	return DefaultGitUsername
}

// env returns the git overrides for one repository. self is the running gokata
// binary, used as the askpass helper; nil env leaves ambient auth in charge.
func (a Auth) env(self string) ([]string, error) {
	switch {
	case a.SSHKeyFile != "":
		return []string{"GIT_SSH_COMMAND=ssh -i " + shellQuote(a.SSHKeyFile) +
			" -o IdentitiesOnly=yes -o BatchMode=yes"}, nil
	case a.usesToken():
		if self == "" {
			return nil, fmt.Errorf("workspace: token auth needs the gokata binary path for askpass")
		}
		env := []string{
			"GIT_ASKPASS=" + self,
			"GIT_ASKPASS_REQUIRE=force",
			"GOKATA_GIT_USERNAME=" + a.username(),
		}
		if a.TokenFile != "" {
			return append(env, "GOKATA_GIT_TOKEN_FILE="+a.TokenFile), nil
		}
		return append(env, "GOKATA_GIT_TOKEN_ENV="+a.TokenEnv), nil
	}
	return nil, nil
}

// Askpass answers git's credential prompt. Git passes the prompt as the only
// argument; the value comes from GOKATA_GIT_TOKEN_FILE or GOKATA_GIT_TOKEN_ENV.
func Askpass(prompt string) (string, error) {
	if strings.Contains(strings.ToLower(prompt), "username") {
		if name := os.Getenv("GOKATA_GIT_USERNAME"); name != "" {
			return name, nil
		}
		return DefaultGitUsername, nil
	}
	if path := os.Getenv("GOKATA_GIT_TOKEN_FILE"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("workspace: read git token file: %w", err)
		}
		return strings.TrimRight(string(data), "\r\n"), nil
	}
	if name := os.Getenv("GOKATA_GIT_TOKEN_ENV"); name != "" {
		if token := os.Getenv(name); token != "" {
			return token, nil
		}
		return "", fmt.Errorf("workspace: git token env %s is empty", name)
	}
	return "", fmt.Errorf("workspace: no git token configured for askpass")
}

// HasCredentials reports a repository URL that carries userinfo or a credential
// query parameter. Those belong in auth, never in the URL.
func HasCredentials(value string) bool {
	if !strings.Contains(value, "://") {
		return false
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return false
	}
	if parsed.User != nil {
		return true
	}
	for name := range parsed.Query() {
		if credentialParam.MatchString(name) {
			return true
		}
	}
	return false
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}
