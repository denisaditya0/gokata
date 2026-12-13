// Package state holds the mutable test state: the per-scenario context,
// fixture loading, the run-mode flags and the currently-executing step.
// It is the only package allowed to keep process-wide mutable test data.
package state

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/denisaditya0/gokata/events"
	"gopkg.in/yaml.v3"
)

// --- Current step (tags logs, events and assertions) ---

// StepRef identifies the step currently executing. The name is for display;
// service/endpoint/condition let the scan attribute captured data without
// parsing that name.
type StepRef struct {
	Name      string `json:"name"`
	Service   string `json:"service,omitempty"`
	Endpoint  string `json:"endpoint,omitempty"`
	Condition string `json:"condition,omitempty"`
}

var (
	stepMu      sync.RWMutex
	currentStep StepRef
)

// SetCurrentStepRef records the whole step identity.
func SetCurrentStepRef(ref StepRef) {
	stepMu.Lock()
	currentStep = ref
	stepMu.Unlock()
}

// SetCurrentStep records only the display name.
func SetCurrentStep(step string) {
	SetCurrentStepRef(StepRef{Name: step})
}

func CurrentStepRef() StepRef {
	stepMu.RLock()
	defer stepMu.RUnlock()
	return currentStep
}

func CurrentStep() string { return CurrentStepRef().Name }

// --- Test Data Store ---

var testDataStore = make(map[string]map[string]interface{})

func ReadTestDataFile(path string) []byte {
	data, err := os.ReadFile(path)
	if err != nil {
		root := ProjectRoot()
		data, err = os.ReadFile(filepath.Join(root, path))
		if err != nil {
			panic(fmt.Sprintf("failed to load test data from %s: %v", path, err))
		}
	}
	return data
}

func ParseTestData(data []byte) {
	if err := yaml.Unmarshal(data, &testDataStore); err != nil {
		panic(fmt.Sprintf("failed to parse YAML test data: %v", err))
	}
}

func LoadTestDataFromYAML(path string) {
	ParseTestData(ReadTestDataFile(path))
}

func LoadTestDataFromJSON(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		panic(fmt.Sprintf("failed to load test data from %s: %v", path, err))
	}
	if err := json.Unmarshal(data, &testDataStore); err != nil {
		panic(fmt.Sprintf("failed to parse JSON test data: %v", err))
	}
}

// ProjectRoot walks up from the working directory until it finds go.mod.
func ProjectRoot() string {
	dir, _ := os.Getwd()
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "."
		}
		dir = parent
	}
}

// --- Test Context ---

type TestContext struct {
	mu       sync.RWMutex
	data     map[string]interface{}
	testData map[string]interface{}
}

var ctx = &TestContext{
	data:     make(map[string]interface{}),
	testData: make(map[string]interface{}),
}

func Ctx() *TestContext { return ctx }

// Carryover
func (c *TestContext) Set(key string, value interface{}) {
	c.mu.Lock()
	c.data[key] = value
	c.mu.Unlock()
	// Record the produce-edge (who writes this key) for the scan/graph.
	if Recording() {
		events.EmitEvent(events.EventProduces, stepKey(CurrentStepRef(), key))
	}
}

func (c *TestContext) Get(key string) interface{} {
	c.mu.RLock()
	v := c.data[key]
	c.mu.RUnlock()
	// Record the require-edge (who reads this key).
	if Recording() {
		events.EmitEvent(events.EventRequires, stepKey(CurrentStepRef(), key))
	}
	return v
}

// stepKey is the payload of a produces/requires event: the step identity plus
// the context key, so the scan never has to parse the display name.
func stepKey(ref StepRef, key string) map[string]string {
	return map[string]string{
		"step": ref.Name, "service": ref.Service, "endpoint": ref.Endpoint,
		"condition": ref.Condition, "key": key,
	}
}

func (c *TestContext) GetString(key string) string {
	v := c.Get(key)
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

func (c *TestContext) GetInt(key string) int {
	v := c.Get(key)
	if v == nil {
		return 0
	}
	switch val := v.(type) {
	case int:
		return val
	case float64:
		return int(val)
	default:
		return 0
	}
}

func (c *TestContext) Has(key string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	_, exists := c.data[key]
	return exists
}

// Test Data
func (c *TestContext) LoadTestData(scenarioName string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if td, exists := testDataStore[scenarioName]; exists {
		c.testData = td
	} else {
		c.testData = make(map[string]interface{})
	}
}

func (c *TestContext) TD(key string) interface{} {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.testData[key]
}

func (c *TestContext) TDString(key string) string {
	v := c.TD(key)
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

func (c *TestContext) TDInt(key string) int {
	v := c.TD(key)
	if v == nil {
		return 0
	}
	switch val := v.(type) {
	case int:
		return val
	case float64:
		return int(val)
	default:
		return 0
	}
}

func (c *TestContext) TDBool(key string) bool {
	v := c.TD(key)
	if v == nil {
		return false
	}
	b, _ := v.(bool)
	return b
}

func (c *TestContext) HasTD(key string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	_, exists := c.testData[key]
	return exists
}

// Clear
func (c *TestContext) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.data = make(map[string]interface{})
	c.testData = make(map[string]interface{})
}
