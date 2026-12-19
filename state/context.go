// Package state holds the mutable test state: the per-scenario context,
// fixture loading, the run-mode flags and the currently-executing step.
// It is the only package allowed to keep process-wide mutable test data.
package state

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"

	"github.com/denisaditya0/gokata/events"
	"gopkg.in/yaml.v3"
)

// --- Console writer ---

var (
	consoleMu sync.RWMutex
	console   io.Writer = os.Stdout
)

// SetConsole swaps the process-wide console writer. The suite package points it
// at GinkgoWriter so per-spec output is captured; tests restore the previous
// writer when they substitute a buffer.
func SetConsole(w io.Writer) {
	if w == nil {
		w = os.Stdout
	}
	consoleMu.Lock()
	console = w
	consoleMu.Unlock()
}

// Console returns the active console writer.
func Console() io.Writer {
	consoleMu.RLock()
	defer consoleMu.RUnlock()
	return console
}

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

var (
	testDataStore = make(map[string]map[string]interface{})
	dataOnce      = new(sync.Once)
	dataMu        sync.Mutex
)

// ResetData clears the loaded fixture snapshot. Tests call it after changing
// data-related environment variables.
func ResetData() {
	dataMu.Lock()
	defer dataMu.Unlock()
	dataOnce = new(sync.Once)
	testDataStore = make(map[string]map[string]interface{})
}

var dataEnvPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// ensureData loads fixtures once on first use, so suites do not need hooks to
// populate the store. GOKATA_DATA_SOURCE=hooks keeps the older behavior.
// Fixture paths are always under the project's tests/data directory.
func ensureData() {
	dataMu.Lock()
	once := dataOnce
	dataMu.Unlock()
	once.Do(loadData)
}

func loadData() {
	dataMu.Lock()
	defer dataMu.Unlock()
	if os.Getenv("GOKATA_DATA_SOURCE") == "hooks" {
		return
	}
	// Fixtures are confined to the suite's tests/data tree; no external file
	// path is honoured here.
	env := os.Getenv("DATA_ENV")
	if env == "" {
		return
	}
	if !dataEnvPattern.MatchString(env) {
		fmt.Fprintf(os.Stderr, "state: invalid DATA_ENV %q; use letters, digits, _ or -\n", env)
		return
	}
	root := ProjectRoot()
	single := filepath.Join(root, "tests", "data", env+".yaml")
	if raw, err := os.ReadFile(single); err == nil {
		ParseTestData(raw)
		return
	}
	pattern := filepath.Join(root, "tests", "data", "service", "*", env+".yaml")
	paths, _ := filepath.Glob(pattern)
	if len(paths) == 0 {
		fmt.Fprintf(os.Stderr, "state: no test data for env %q; checked %s and %s\n", env, single, pattern)
		return
	}
	sort.Strings(paths)
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			panic(fmt.Sprintf("state: data file %s: %v", path, err))
		}
		ParseTestData(raw)
	}
}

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
	c.LoadTestDataFor(scenarioName, "", nil)
}

// LoadTestDataFor asks the registered provider for this scenario's data.
func (c *TestContext) LoadTestDataFor(name, dataKey string, labels map[string][]string) {
	data := currentProvider().Load(name, dataKey, labels)
	c.mu.Lock()
	defer c.mu.Unlock()
	if data == nil {
		data = make(map[string]interface{})
	}
	c.testData = data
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
