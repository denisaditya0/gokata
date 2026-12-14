package store

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Factory builds a Store from the opaque options of plugins.store.
type Factory func(opts map[string]any) (Store, error)

var (
	registryMu sync.RWMutex
	registry   = map[string]Factory{}
)

// RegisterStore installs a backend under a config `type` value.
func RegisterStore(name string, factory Factory) error {
	if name == "" || factory == nil {
		return fmt.Errorf("store: invalid registration")
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	if _, exists := registry[name]; exists {
		return fmt.Errorf("store: type %q already registered", name)
	}
	registry[name] = factory
	return nil
}

// Open builds the named backend.
func Open(name string, opts map[string]any) (Store, error) {
	registryMu.RLock()
	factory, ok := registry[name]
	registryMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("store: unknown type %q (registered: %s)", name, registered())
	}
	return factory(opts)
}

// FromConfig resolves plugins.store. No plugin means the filesystem default,
// with defaultRoot honouring the existing --store flag.
func FromConfig(plugins map[string]map[string]any, defaultRoot string) (Store, error) {
	opts := plugins["store"]
	if len(opts) == 0 {
		root := defaultRoot
		if root == "" {
			root = "reports"
		}
		return NewFS(root)
	}
	typ := stringOpt(opts, "type")
	if typ == "" {
		typ = "filesystem"
	}
	if typ == "filesystem" && stringOpt(opts, "path") == "" && defaultRoot != "" {
		copyOfOpts := map[string]any{}
		for key, value := range opts {
			copyOfOpts[key] = value
		}
		copyOfOpts["path"] = defaultRoot
		opts = copyOfOpts
	}
	return Open(typ, opts)
}

func stringOpt(opts map[string]any, key string) string {
	value, _ := opts[key].(string)
	return value
}

func registered() string {
	registryMu.RLock()
	defer registryMu.RUnlock()
	names := make([]string, 0, len(registry))
	for name := range registry {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

func init() {
	_ = RegisterStore("filesystem", func(opts map[string]any) (Store, error) {
		path := stringOpt(opts, "path")
		if path == "" {
			path = "reports"
		}
		return NewFS(path)
	})
	_ = RegisterStore("sqlite", func(opts map[string]any) (Store, error) {
		dsn, ok := opts["dsn"].(string)
		if !ok || dsn == "" {
			return nil, fmt.Errorf("store: sqlite: plugins.store.dsn must be a non-empty string")
		}
		return NewSQLite(dsn)
	})
}
