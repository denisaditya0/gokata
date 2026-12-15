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
	urlPasswordPat    = regexp.MustCompile(`(?i)(https?://)[^/@\s]+@`)
	urlCredentialPat  = regexp.MustCompile(`(?i)([?&][a-z0-9_-]*(?:token|key|secret|password|passwd|api[_-]?key|apikey|credential|sig|signature)[a-z0-9_-]*=)[^&\s"']+`)
)

// Redactor masks text using one environment snapshot. Create one per
// request, stream or report; the one-shot helpers create their own.
type Redactor struct {
	secrets []string
}

func newTextRedactor() Redactor {
	var values []string
	for _, entry := range os.Environ() {
		name, value, ok := strings.Cut(entry, "=")
		if ok && !benignEnvNames[name] && isSensitive(name) && len(value) >= 8 {
			values = append(values, value)
		}
	}
	sort.Slice(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	return Redactor{secrets: values}
}

func (r Redactor) mask(text string) string {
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

func (r Redactor) maskSegment(text string) string {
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
	out = urlPasswordPat.ReplaceAllString(out, "${1}***@")
	out = urlCredentialPat.ReplaceAllString(out, "${1}***")
	return out
}

// NewRedactor captures the current process environment once.
func NewRedactor() Redactor { return newTextRedactor() }

// Text masks free text with the captured environment snapshot.
func (r Redactor) Text(text string) string { return r.mask(text) }

// Value deep-copies v, masking credential keys and free text.
func (r Redactor) Value(v interface{}) interface{} { return redactWith(r, v) }

// URL masks userinfo passwords and credential-shaped query values. Input that
// is not an absolute URL falls back to text masking.
func (r Redactor) URL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return r.mask(raw)
	}
	if u.User != nil {
		if _, ok := u.User.Password(); ok {
			u.User = url.UserPassword(u.User.Username(), "***")
		} else {
			// A token-only userinfo (e.g. https://ghp_secret@host) is a credential.
			u.User = url.User("***")
		}
	}
	query := u.Query()
	for key := range query {
		lower := strings.ToLower(key)
		if !isSensitive(key) && lower != "sig" && lower != "signature" {
			continue
		}
		if placeholderPat.MatchString(query.Get(key)) {
			continue
		}
		query.Set(key, "***")
	}
	encoded := query.Encode()
	for key := range query {
		if value := query.Get(key); placeholderPat.MatchString(value) {
			encoded = strings.ReplaceAll(encoded, url.QueryEscape(value), value)
		}
	}
	u.RawQuery = encoded
	return r.mask(u.String())
}

// RedactText masks free text with a fresh environment snapshot.
func RedactText(text string) string { return NewRedactor().Text(text) }

// RedactURL masks URL credentials with a fresh environment snapshot.
func RedactURL(raw string) string { return NewRedactor().URL(raw) }

// Redact returns a deep copy with sensitive keys masked and free text passed
// through RedactText.
func Redact(v interface{}) interface{} { return NewRedactor().Value(v) }

// maskSensitive hides a sensitive value while keeping its JSON shape, so typed
// clients can still decode the response after redaction.
func maskSensitive(r Redactor, v interface{}) interface{} {
	switch value := v.(type) {
	case map[string]interface{}:
		out := make(map[string]interface{}, len(value))
		for key, item := range value {
			out[key] = maskSensitive(r, item)
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(value))
		for i, item := range value {
			out[i] = maskSensitive(r, item)
		}
		return out
	default:
		return "***"
	}
}

func redactWith(r Redactor, v interface{}) interface{} {
	switch value := v.(type) {
	case map[string]interface{}:
		out := make(map[string]interface{}, len(value))
		for key, item := range value {
			if isSensitive(key) {
				out[key] = maskSensitive(r, item)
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
