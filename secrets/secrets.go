package secrets

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// ErrMissing reports a placeholder with no value. The variable name is in the
// error text, never the value.
var ErrMissing = errors.New("secrets: variable not set")

// Missing is the typed form of ErrMissing (lint E007 on the validate side).
type Missing struct {
	Var string
}

// ReservedEnv reports environment variables that carry credentials. A child
// process that runs client code must not inherit them.
func ReservedEnv(name string) bool {
	upper := strings.ToUpper(name)
	if strings.HasPrefix(upper, "GOKATA_GIT_") {
		return true
	}
	switch upper {
	case "GOKATA_AUTH_USER", "GOKATA_AUTH_PASSWORD", "GOKATA_AUTH_PASSWORD_FILE",
		"GIT_ASKPASS", "GIT_ASKPASS_REQUIRE", "SSH_ASKPASS":
		return true
	}
	return false
}

func (e *Missing) Error() string {
	return fmt.Sprintf("secrets: ${%s} is not set (E007)", e.Var)
}

func (e *Missing) Unwrap() error { return ErrMissing }

// Provider resolves one variable name to its value.
type Provider interface {
	Lookup(ctx context.Context, name string) (string, error)
}

// Env reads from the process environment.
type Env struct{}

func (Env) Lookup(ctx context.Context, name string) (string, error) {
	if err := validName(name); err != nil {
		return "", err
	}
	v, ok := os.LookupEnv(name)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !ok {
		return "", &Missing{Var: name}
	}
	return v, nil
}

// Files reads each variable from a file named after it in Dir. A trailing
// newline is removed so mounted Kubernetes secrets work verbatim.
type Files struct {
	Dir string
}

func (f Files) Lookup(ctx context.Context, name string) (string, error) {
	if err := validName(name); err != nil {
		return "", err
	}
	if f.Dir == "" {
		return "", errors.New("secrets: empty files directory")
	}
	data, err := os.ReadFile(filepath.Join(f.Dir, name))
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if errors.Is(err, os.ErrNotExist) {
		return "", &Missing{Var: name}
	}
	if err != nil {
		return "", fmt.Errorf("secrets: read %s: %w", name, err)
	}
	return trimOneNewline(string(data)), nil
}

// Chain tries each provider in order and returns the first value found.
type Chain []Provider

func (c Chain) Lookup(ctx context.Context, name string) (string, error) {
	if err := validName(name); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	for _, p := range c {
		v, err := p.Lookup(ctx, name)
		if err == nil {
			return v, nil
		}
		if !errors.Is(err, ErrMissing) {
			return "", err
		}
	}
	return "", &Missing{Var: name}
}

var (
	varPattern  = regexp.MustCompile(`\$\{([^}]*)\}`)
	namePattern = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
)

func validName(name string) error {
	if !namePattern.MatchString(name) || reservedName(name) {
		return fmt.Errorf("secrets: invalid variable name %q", name)
	}
	return nil
}

// reservedName rejects Windows device names, which would otherwise resolve to
// a device instead of a mounted file.
func reservedName(name string) bool {
	switch name {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(name) == 4 && (name[:3] == "COM" || name[:3] == "LPT") && name[3] >= '1' && name[3] <= '9' {
		return true
	}
	return false
}

func trimOneNewline(s string) string {
	if strings.HasSuffix(s, "\n") {
		s = s[:len(s)-1]
		if strings.HasSuffix(s, "\r") {
			s = s[:len(s)-1]
		}
	} else if strings.HasSuffix(s, "\r") {
		s = s[:len(s)-1]
	}
	return s
}

func sortedKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Interpolate expands ${VAR} in every string in v, recursively. Missing
// variables are an error; no partial value is returned.
func Interpolate(ctx context.Context, p Provider, v any) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch t := v.(type) {
	case string:
		var firstErr error
		out := varPattern.ReplaceAllStringFunc(t, func(match string) string {
			name := match[2 : len(match)-1]
			if err := validName(name); err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("secrets: invalid placeholder ${%s} (E007)", name)
				}
				return ""
			}
			value, err := p.Lookup(ctx, name)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				return ""
			}
			return value
		})
		if firstErr != nil {
			return nil, firstErr
		}
		return out, nil
	case map[string]any:
		out := make(map[string]any, len(t))
		for _, k := range sortedKeys(t) {
			expanded, err := Interpolate(ctx, p, t[k])
			if err != nil {
				return nil, err
			}
			out[k] = expanded
		}
		return out, nil
	case map[string]string:
		out := make(map[string]string, len(t))
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			expanded, err := Interpolate(ctx, p, t[k])
			if err != nil {
				return nil, err
			}
			out[k], _ = expanded.(string)
		}
		return out, nil
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			expanded, err := Interpolate(ctx, p, val)
			if err != nil {
				return nil, err
			}
			out[i] = expanded
		}
		return out, nil
	case []string:
		out := make([]string, len(t))
		for i, val := range t {
			expanded, err := Interpolate(ctx, p, val)
			if err != nil {
				return nil, err
			}
			out[i], _ = expanded.(string)
		}
		return out, nil
	default:
		return v, nil
	}
}
