package state

import (
	"reflect"
	"sync"
)

// DataProvider resolves the data block for one scenario. The client owns the
// source: YAML fixtures, a database, an API, or anything else. Name and labels
// are passed so the provider can decide how to select data.
type DataProvider interface {
	Load(name, dataKey string, labels map[string][]string) map[string]interface{}
}

// YAMLProvider is the default: blocks come from tests/data/<DATA_ENV>.yaml (or
// the per-service files) and are selected by a fixture/data label, an explicit
// data key, or the scenario name, in that order.
type YAMLProvider struct{}

func (YAMLProvider) Load(name, dataKey string, labels map[string][]string) map[string]interface{} {
	ensureData()
	for _, key := range []string{
		labelValue(labels, "fixture"), labelValue(labels, "data"), dataKey, name,
	} {
		if key == "" {
			continue
		}
		if data, ok := testDataStore[key]; ok {
			return data
		}
	}
	return map[string]interface{}{}
}

func labelValue(labels map[string][]string, name string) string {
	values := labels[name]
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

var (
	providerMu sync.RWMutex
	provider   DataProvider = YAMLProvider{}
)

// RegisterDataProvider replaces the data source, typically from a suite hook.
// The loaded snapshot is cleared so the new provider is used immediately.
func RegisterDataProvider(p DataProvider) {
	if p == nil {
		return
	}
	value := reflect.ValueOf(p)
	if value.Kind() == reflect.Pointer && value.IsNil() {
		return
	}
	providerMu.Lock()
	provider = p
	providerMu.Unlock()
	ResetData()
}

// ResetDataProvider restores the default YAML provider.
func ResetDataProvider() {
	providerMu.Lock()
	provider = YAMLProvider{}
	providerMu.Unlock()
	ResetData()
}

func currentProvider() DataProvider {
	providerMu.RLock()
	defer providerMu.RUnlock()
	return provider
}
