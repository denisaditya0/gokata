package serve

import (
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"net/http"
	"os"
	"strings"
)

// Middleware wraps the REST handler. Auth is an adapter-level plugin: the
// default server has none (D5).
type Middleware func(http.Handler) http.Handler

// BasicAuth returns middleware enforcing HTTP basic auth for the given users.
// Both sides are hashed so the comparison has fixed length and runs even when
// the username is unknown. Credentials are never logged.
func BasicAuth(users map[string]string, realm string) Middleware {
	credentials := make(map[string]string, len(users))
	for user, password := range users {
		credentials[user] = password
	}
	if realm == "" {
		realm = "gokata"
	}
	// A quoted-string realm cannot contain quotes, backslashes or control
	// characters; replace them rather than emitting a malformed header.
	realm = strings.Map(func(r rune) rune {
		switch {
		case r == '"':
			return '\''
		case r == '\\':
			return ' '
		case r >= ' ' && r <= '~':
			return r
		default:
			return ' '
		}
	}, realm)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, password, ok := r.BasicAuth()
			expected, found := credentials[user]
			supplied := sha256.Sum256([]byte(password))
			wanted := sha256.Sum256([]byte(expected))
			match := subtle.ConstantTimeCompare(supplied[:], wanted[:]) == 1
			if !ok || !found || !match {
				w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Basic realm="%s"`, realm))
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// BasicAuthFromEnv enables basic auth when a user and a password are present.
// The password may be supplied through GOKATA_AUTH_PASSWORD_FILE instead of
// the environment. A half-configured auth setup is an error, never open access.
func BasicAuthFromEnv() (Middleware, error) {
	user := os.Getenv("GOKATA_AUTH_USER")
	password := os.Getenv("GOKATA_AUTH_PASSWORD")
	if path := os.Getenv("GOKATA_AUTH_PASSWORD_FILE"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("auth: password file: %w", err)
		}
		password = strings.TrimRight(string(data), "\r\n")
	}
	if user == "" && password == "" {
		return nil, nil
	}
	if user == "" || password == "" {
		return nil, fmt.Errorf("auth: set both GOKATA_AUTH_USER and a password source")
	}
	return BasicAuth(map[string]string{user: password}, "gokata"), nil
}
