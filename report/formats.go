package report

import "sort"

// Formats returns the registered renderer names in sorted order.
func Formats() []string {
	renderersMu.RLock()
	defer renderersMu.RUnlock()
	names := make([]string, 0, len(renderers))
	for name := range renderers {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// HasFormat reports whether a renderer is registered under name.
func HasFormat(name string) bool {
	renderersMu.RLock()
	defer renderersMu.RUnlock()
	_, ok := renderers[name]
	return ok
}

// ContentType maps a format to the HTTP type used when serving it.
func ContentType(name string) string {
	switch name {
	case "html":
		return "text/html; charset=utf-8"
	case "markdown":
		return "text/markdown; charset=utf-8"
	case "junit":
		return "application/xml"
	default:
		return "application/json"
	}
}
