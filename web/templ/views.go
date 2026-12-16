// Package views holds the server-rendered dashboard components generated from
// .templ sources. The only client script is the external live-events listener.
package views

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/denisaditya0/gokata/graph"
	"github.com/denisaditya0/gokata/suite"
)

// matches implements label filtering without scripting: the page links reload
// it with query parameters, and Go decides which scenarios to show.
func matches(sc graph.Scenario, service string, filters map[string]string) bool {
	if service != "" && !contains(sc.Services, service) && sc.Service != service {
		return false
	}
	for namespace, want := range filters {
		if !contains(labelGroups(sc)[namespace], want) {
			return false
		}
	}
	return true
}

// labelGroups reads namespaced labels from the journey. Older or hand-built
// journeys may only carry flattened labels, so parse those as a fallback.
func labelGroups(sc graph.Scenario) map[string][]string {
	if len(sc.LabelGroups) > 0 {
		return sc.LabelGroups
	}
	groups := map[string][]string{}
	for _, label := range sc.Labels {
		name, value, ok := strings.Cut(label, ":")
		if ok && name != "" && value != "" {
			groups[name] = append(groups[name], value)
		}
	}
	return groups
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

// labelBuckets groups the flattened scenario labels by namespace so the
// dashboard can offer filters without hardcoding client label names.
func labelBuckets(j graph.Journey) map[string][]string {
	seen := map[string]map[string]bool{}
	for _, sc := range j.Scenarios {
		for name, values := range labelGroups(sc) {
			if name == "" {
				continue
			}
			if seen[name] == nil {
				seen[name] = map[string]bool{}
			}
			for _, value := range values {
				if value != "" {
					seen[name][value] = true
				}
			}
		}
	}
	buckets := map[string][]string{}
	for name, values := range seen {
		for value := range values {
			buckets[name] = append(buckets[name], value)
		}
		sort.Strings(buckets[name])
	}
	return buckets
}

func labelNamespaces(buckets map[string][]string) []string {
	names := make([]string, 0, len(buckets))
	for name := range buckets {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func formatLabels(labels map[string][]string) string {
	parts := []string{}
	for namespace, values := range labels {
		for _, value := range values {
			parts = append(parts, namespace+":"+value)
		}
	}
	sort.Strings(parts)
	return formatList(parts)
}

func jsonText(data json.RawMessage) string {
	if len(data) == 0 {
		return ""
	}
	return string(data)
}

func pct(rate float64) string {
	return fmt.Sprintf("%.0f%%", rate*100)
}

// liveAttr enables the external SSE listener only while a run can still emit
// events; terminal runs render the persisted timeline without scripting.
func liveAttr(status string) string {
	switch status {
	case "passed", "failed", "error", "timed_out", "cancelled":
		return "false"
	default:
		return "true"
	}
}

func statusValues() []string {
	return []string{"passed", "failed", "error", "timed_out", "cancelled", "queued", "running"}
}

func runsLink(status, label string, limit, offset int) string {
	if offset < 0 {
		offset = 0
	}
	values := url.Values{}
	if status != "" {
		values.Set("status", status)
	}
	if label != "" {
		values.Set("label", label)
	}
	values.Set("limit", fmt.Sprint(limit))
	values.Set("offset", fmt.Sprint(offset))
	return "/runs?" + values.Encode()
}
