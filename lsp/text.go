package lsp

import "strings"

// stepContext is the step flow map around the cursor: key/value pairs already
// typed, the key being typed, and the partial value after it.
type stepContext struct {
	pairs   map[string]string
	key     string
	partial string
}

func stepAt(text string, line, character int) stepContext {
	ctx := stepContext{}
	lines := strings.Split(text, "\n")
	if line < 0 || line >= len(lines) {
		ctx.pairs = map[string]string{}
		return ctx
	}
	row := lines[line]
	if character < 0 {
		character = 0
	}
	if character > len(row) {
		character = len(row)
	}
	prefix := row[:character]
	body := prefix
	if open := strings.LastIndex(prefix, "{"); open >= 0 {
		body = prefix[open+1:]
	}
	ctx.pairs, ctx.key, ctx.partial, _ = parseFragments(body)
	if strings.HasSuffix(strings.TrimSpace(prefix), "}") {
		ctx.key, ctx.partial = "", ""
	}
	return ctx
}

// stepPairs reads the whole step line, so go-to-keyword works wherever the
// cursor sits on it — including the endpoint, which precedes service.
func stepPairs(text string, line int) map[string]string {
	lines := strings.Split(text, "\n")
	if line < 0 || line >= len(lines) {
		return map[string]string{}
	}
	body := lines[line]
	if open := strings.LastIndex(body, "{"); open >= 0 {
		body = body[open+1:]
	}
	pairs, _, _, _ := parseFragments(body)
	return pairs
}

// parseFragments splits a flow-map body. openKey reports whether the last
// fragment names a key without a complete value.
func parseFragments(body string) (map[string]string, string, string, bool) {
	pairs := map[string]string{}
	body = strings.TrimPrefix(strings.TrimSpace(body), "- ")
	fragments := strings.Split(body, ",")
	last := strings.TrimSpace(fragments[len(fragments)-1])
	openKey := last == "" || !strings.Contains(last, ":")
	key, partial := "", ""
	for _, fragment := range fragments {
		fragment = strings.TrimSpace(fragment)
		colon := strings.Index(fragment, ":")
		if colon < 0 {
			continue
		}
		name := unquote(strings.TrimSpace(fragment[:colon]))
		if name == "" {
			continue
		}
		value := unquote(strings.TrimSpace(strings.TrimSuffix(fragment[colon+1:], "}")))
		pairs[name] = value
		key, partial = name, value
	}
	if openKey {
		key, partial = "", ""
	}
	return pairs, key, partial, openKey
}

func unquote(value string) string {
	return strings.Trim(value, "\"'")
}
