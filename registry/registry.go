// Package registry maps service names to their keyword implementations and
// provides the static validation used by `gokata lint` (K-series).
package registry

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
)

var (
	mu           sync.RWMutex
	serviceCache = make(map[string]serviceEntry)
	declared     = map[string][]string{}
)

type serviceEntry struct {
	value reflect.Value
	kind  string
}

// Steps is the embeddable base type for keyword Sets.
type Steps struct{}

// Keyword kinds. Kinds are client-registered; the framework ships only http.
const (
	KindHTTP     = "http"
	KindDatabase = "database"
)

// Option configures a service registration.
type Option func(*serviceEntry)

// Kind sets the keyword kind for a service (for example KindDatabase).
// When omitted, kind defaults to KindHTTP.
func Kind(kind string) Option {
	return func(e *serviceEntry) { e.kind = kind }
}

// RegisterServiceSteps registers a service's keyword set under its name.
func RegisterServiceSteps(service string, steps interface{}, opts ...Option) {
	e := serviceEntry{value: reflect.ValueOf(steps), kind: KindHTTP}
	for _, opt := range opts {
		if opt != nil {
			opt(&e)
		}
	}
	mu.Lock()
	serviceCache[service] = e
	mu.Unlock()
}

// Lookup returns the registered keyword set for a service.
func Lookup(service string) (reflect.Value, bool) {
	mu.RLock()
	defer mu.RUnlock()
	e, exists := serviceCache[service]
	if !exists {
		return reflect.Value{}, false
	}
	return e.value, true
}

// KindOf returns the registered kind for a service, or empty when unknown.
func KindOf(service string) string {
	mu.RLock()
	defer mu.RUnlock()
	return serviceCache[service].kind
}

// Services returns every registered service name (for lint/IR).
func Services() []string {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]string, 0, len(serviceCache))
	for name := range serviceCache {
		out = append(out, name)
	}
	return out
}

// RegisterConditions declares the conditions an endpoint implements (D11).
// The declaration is the contract static checks compare against; endpoints must
// be unique across services for this registry.
func RegisterConditions(endpoint string, conditions ...string) {
	mu.Lock()
	declared[endpoint] = append([]string(nil), conditions...)
	mu.Unlock()
}

// Conditions returns the declared conditions for an endpoint, if any.
func Conditions(endpoint string) []string {
	mu.RLock()
	defer mu.RUnlock()
	return declared[endpoint]
}

// ValidateServices reports the required services that were never registered
// (typically a missing blank import in the suite bootstrap). It returns an
// error instead of exiting: an os.Exit inside SynchronizedBeforeSuite phase 1
// leaves the other parallel processes waiting for a server that never reports.
func ValidateServices(services ...string) error {
	mu.RLock()
	var missing []string
	for _, s := range services {
		if _, exists := serviceCache[s]; !exists {
			missing = append(missing, s)
		}
	}
	mu.RUnlock()
	if len(missing) == 0 {
		return nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "registry: services not registered: %s; add a blank import for each in the suite bootstrap", strings.Join(missing, ", "))
	for _, s := range missing {
		fmt.Fprintf(&b, "\n  _ \"github.com/denisaditya0/gokata/tests/steps/service/%s\"", s)
	}
	return errors.New(b.String())
}

// ToPascalCase maps a kebab-case endpoint onto its Execute method name:
// "get-product" -> "GetProduct" (so Execute + ToPascalCase == ExecuteGetProduct).
func ToPascalCase(s string) string {
	parts := strings.Split(s, "-")
	for i, part := range parts {
		if len(part) > 0 {
			parts[i] = strings.ToUpper(part[:1]) + part[1:]
		}
	}
	return strings.Join(parts, "")
}
