package lsp

import (
	"path/filepath"
	"sort"

	"github.com/denisaditya0/gokata/astx"
)

// Index is the static keyword view used by completion and go-to-keyword.
type Index struct {
	root       string
	services   []string
	byService  map[string][]string
	conditions map[string][]string
	source     map[string]string
	endpoints  []string
}

func BuildIndex(scan *astx.Scan, root string) *Index {
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = root
	}
	idx := &Index{
		root:       abs,
		byService:  map[string][]string{},
		conditions: map[string][]string{},
		source:     map[string]string{},
	}
	seenServices := map[string]bool{}
	seenEndpoints := map[string]bool{}
	for _, kw := range scan.Keywords {
		key := keywordKey(kw.Service, kw.Endpoint)
		if !seenServices[kw.Service] {
			seenServices[kw.Service] = true
			idx.services = append(idx.services, kw.Service)
		}
		if !contains(idx.byService[kw.Service], kw.Endpoint) {
			idx.byService[kw.Service] = append(idx.byService[kw.Service], kw.Endpoint)
		}
		if !seenEndpoints[kw.Endpoint] {
			seenEndpoints[kw.Endpoint] = true
			idx.endpoints = append(idx.endpoints, kw.Endpoint)
		}
		idx.conditions[key] = kw.EffectiveConditions()
		idx.source[key] = kw.Source
	}
	sort.Strings(idx.services)
	sort.Strings(idx.endpoints)
	for service, endpoints := range idx.byService {
		sort.Strings(endpoints)
		idx.byService[service] = endpoints
	}
	for key, conditions := range idx.conditions {
		sort.Strings(conditions)
		idx.conditions[key] = conditions
	}
	return idx
}

func keywordKey(service, endpoint string) string {
	return service + "\x00" + endpoint
}

func (idx *Index) hasService(service string) bool {
	_, ok := idx.byService[service]
	return ok
}

func (idx *Index) endpointsFor(service string) []string {
	return idx.byService[service]
}

func (idx *Index) conditionsFor(service, endpoint string) []string {
	return idx.conditions[keywordKey(service, endpoint)]
}

func (idx *Index) sourceFor(service, endpoint string) (string, bool) {
	source, ok := idx.source[keywordKey(service, endpoint)]
	return source, ok
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}
