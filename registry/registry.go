// Package registry maps service names to their keyword implementations and
// provides the static validation used by `gokata lint` (K-series).
package registry

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
)

var (
	mu           sync.RWMutex
	serviceCache = make(map[string]reflect.Value)
	declared     = map[string][]string{}
)

// Steps is the embeddable base type for keyword Sets.
type Steps struct{}

// RegisterServiceSteps registers a service's keyword set under its name.
func RegisterServiceSteps(service string, steps interface{}) {
	mu.Lock()
	serviceCache[service] = reflect.ValueOf(steps)
	mu.Unlock()
}

// Lookup returns the registered keyword set for a service.
func Lookup(service string) (reflect.Value, bool) {
	mu.RLock()
	defer mu.RUnlock()
	v, exists := serviceCache[service]
	return v, exists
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

// ValidateServices fails fast when a required service was never registered
// (typically a missing blank import in the suite bootstrap).
func ValidateServices(services ...string) {
	mu.RLock()
	var missing []string
	for _, s := range services {
		if _, exists := serviceCache[s]; !exists {
			missing = append(missing, s)
		}
	}
	mu.RUnlock()
	if len(missing) > 0 {
		fmt.Printf("\n❌ Services not registered: %v\n\n", missing)
		fmt.Println("   Add blank imports in 0_suite_test.go:")
		for _, s := range missing {
			fmt.Printf("     _ \"github.com/denisaditya0/gokata/tests/steps/service/%s\"\n", s)
		}
		fmt.Println()
		os.Exit(1)
	}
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
