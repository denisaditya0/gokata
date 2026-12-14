// Package views holds the server-rendered dashboard components generated from
// .templ sources. There is no client-side JavaScript.
package views

import (
	"net/url"
	"strings"

	"github.com/denisaditya0/gokata/graph"
	"github.com/denisaditya0/gokata/suite"
)

// matches implements label filtering without scripting: the page links reload
// it with query parameters, and Go decides which scenarios to show.
func matches(sc graph.Scenario, service, project, env string) bool {
	if service != "" && !contains(sc.Services, service) && sc.Service != service {
		return false
	}
	if project != "" && !contains(sc.Project, project) {
		return false
	}
	if env != "" && !contains(sc.Env, env) {
		return false
	}
	return true
}

func contains(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

func query(key, value string) string {
	return "/?" + url.QueryEscape(key) + "=" + url.QueryEscape(value)
}

func formatList(values []string) string {
	return strings.Join(values, ", ")
}

func assertLabel(a suite.Assert) string {
	if a.Desc != "" {
		return a.Desc
	}
	if a.Path != "" {
		return a.Kind + " " + a.Path
	}
	return a.Kind
}
