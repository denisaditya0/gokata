package events

import (
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
)

// sensitiveFragments are the key fragments §5.3 requires masking.
var sensitiveFragments = []string{
	"password", "passwd", "pwd", "token", "authorization", "secret", "cookie",
	"api_key", "api-key", "apikey", "credential", "private_key", "private-key",
	"privatekey", "access-key",
}

// benignEnvNames hold paths, not credential values; masking them destroys
// diagnostics such as file:line in failure messages.
var benignEnvNames = map[string]bool{
	"PWD": true, "OLDPWD": true, "GOOGLE_APPLICATION_CREDENTIALS": true,
}

func isSensitive(key string) bool {
	lower := strings.ToLower(key)
	for _, fragment := range sensitiveFragments {
		if strings.Contains(lower, fragment) {
			return true
		}
	}
	return false
}

var (
	pemPattern        = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`)
	authorizationPat  = regexp.MustCompile(`(?i)(authorization\s*[:=]\s*)[^\r\n,;"'}\]]+`)
	bearerPattern     = regexp.MustCompile(`(?i)\b(bearer\s+)[A-Za-z0-9._~+/-]{16,}`)
	jwtPattern        = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`)
	credentialPairPat = regexp.MustCompile(`(?i)(["']?)([a-z0-9_-]*(?:password|passwd|pwd|token|secret|cookie|authorization|api[_-]?key|apikey|credential)[a-z0-9_-]*)(["']?)(\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;&)\]}"'{\[]+)`)
	placeholderPat    = regexp.MustCompile(`\$\{[^}]*\}`)
	urlPasswordPat    = regexp.MustCompile(`(?i)(https?://[^/@\s]+):([^@\s]+)@`)
	urlCredentialPat  = regexp.MustCompile(`(?i)([?&][a-z0-9_-]*(?:token|key|secret|password|passwd|api[_-]?key|apikey|credential|sig|signature)[a-z0-9_-]*=)[^&\s"']+`)
)

type textRedactor struct {
	secrets []string
}

func newTextRedactor() textRedactor {
	var values []string
	for _, entry := range os.Environ() {
		name, value, ok := strings.Cut(entry, "=")
		if ok && !benignEnvNames[name] && isSensitive(name) && len(value) >= 8 {
			values = append(values, value)
		}
	}
	sort.Slice(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	return textRedactor{secrets: values}
}

func (r textRedactor) mask(text string) string {
	// ${VAR} names a variable, not its value; E007 must keep it intact. Mask
	// each segment around placeholders so no pattern can consume them.
	segments := placeholderPat.Split(text, -1)
	placeholders := placeholderPat.FindAllString(text, -1)
	var out strings.Builder
	for i, segment := range segments {
		out.WriteString(r.maskSegment(segment))
		if i < len(placeholders) {
			out.WriteString(placeholders[i])
		}
	}
	return out.String()
}

func (r textRedactor) maskSegment(text string) string {
	out := text
	for _, secret := range r.secrets {
		out = strings.ReplaceAll(out, secret, "***")
	}
	out = pemPattern.ReplaceAllString(out, "***")
	out = authorizationPat.ReplaceAllString(out, "${1}***")
	out = bearerPattern.ReplaceAllString(out, "${1}***")
	out = jwtPattern.ReplaceAllString(out, "***")
	out = credentialPairPat.ReplaceAllStringFunc(out, func(match string) string {
		parts := credentialPairPat.FindStringSubmatch(match)
		quote := ""
		if strings.HasPrefix(parts[5], `"`) {
			quote = `"`
		} else if strings.HasPrefix(parts[5], "'") {
			quote = "'"
		}
		return parts[1] + parts[2] + parts[3] + parts[4] + quote + "***" + quote
	})
	out = urlPasswordPat.ReplaceAllString(out, "${1}:***@")
	out = urlCredentialPat.ReplaceAllString(out, "${1}***")
	return out
}

// RedactText masks credentials that survive key-based redaction: values of
// credential-named environment variables, PEM blocks, URL credentials,
// Authorization values, bearer tokens, JWTs and credential key/value pairs.
func RedactText(text string) string { return newTextRedactor().mask(text) }

// RedactURL masks userinfo passwords and credential-shaped query values.
// Input that is not an absolute URL falls back to RedactText.
func RedactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return RedactText(raw)
	}
	if u.User != nil {
		if _, ok := u.User.Password(); ok {
			u.User = url.UserPassword(u.User.Username(), "***")
		}
	}
	query := u.Query()
	for key := range query {
		if isSensitive(key) {
			query.Set(key, "***")
		}
	}
	u.RawQuery = query.Encode()
	return u.String()
}

// Redact returns a deep copy with sensitive keys masked and free text passed
// through RedactText.
func Redact(v interface{}) interface{} { return redactWith(newTextRedactor(), v) }

func redactWith(r textRedactor, v interface{}) interface{} {
	switch value := v.(type) {
	case map[string]interface{}:
		out := make(map[string]interface{}, len(value))
		for key, item := range value {
			if isSensitive(key) {
				out[key] = "***"
			} else {
				out[key] = redactWith(r, item)
			}
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(value))
		for i, item := range value {
			out[i] = redactWith(r, item)
		}
		return out
	case string:
		return r.mask(value)
	default:
		return v
	}
}
