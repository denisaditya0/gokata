// Package events emits the NDJSON event stream (suite → scenario → step →
// http → assertion, plus produces/requires dataflow edges). It is the
// integration surface for the live console, the scanner and future sinks.
package events

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	EventSuiteStart    = "suite_start"
	EventSuiteEnd      = "suite_end"
	EventScenarioStart = "scenario_start"
	EventScenarioEnd   = "scenario_end"
	EventStep          = "step"
	EventHTTP          = "http"
	EventAssertion     = "assertion"
	EventProduces      = "produces"
	EventRequires      = "requires"
)

type Event struct {
	Type      string      `json:"type"`
	Timestamp string      `json:"timestamp"`
	Data      interface{} `json:"data"`
}

// Record is one decoded line of the NDJSON stream.
type Record struct {
	Type      string          `json:"type"`
	Timestamp string          `json:"timestamp"`
	Data      json.RawMessage `json:"data"`
}

// ReadFile decodes every record in path.
func ReadFile(path string) ([]Record, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	records, err := Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return records, nil
}

// Parse decodes every record in an NDJSON stream.
func Parse(data []byte) ([]Record, error) {
	var out []Record
	for i, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var r Record
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			return nil, fmt.Errorf("line %d: invalid event: %w", i+1, err)
		}
		out = append(out, r)
	}
	return out, nil
}

// sensitiveFragments are the key fragments §5.3 requires masking.
var sensitiveFragments = []string{
	"password", "token", "authorization", "secret", "cookie",
	"api_key", "apikey", "credential",
}

func isSensitive(key string) bool {
	lk := strings.ToLower(key)
	for _, f := range sensitiveFragments {
		if strings.Contains(lk, f) {
			return true
		}
	}
	return false
}

// Redact returns a deep copy with values under sensitive keys masked.
func Redact(v interface{}) interface{} {
	switch t := v.(type) {
	case map[string]interface{}:
		out := make(map[string]interface{}, len(t))
		for k, val := range t {
			if isSensitive(k) {
				out[k] = "***"
			} else {
				out[k] = Redact(val)
			}
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(t))
		for i, val := range t {
			out[i] = Redact(val)
		}
		return out
	default:
		return v
	}
}

var (
	eventsFile  *os.File
	eventsMu    sync.Mutex
	eventsOn    atomic.Bool
	writeFailed bool
)

func init() { eventsOn.Store(Path() != "") }

// Path returns the NDJSON destination: GOKATA_EVENTS_FILE, then legacy EVENTS_FILE.
func Path() string {
	if p := os.Getenv("GOKATA_EVENTS_FILE"); p != "" {
		return p
	}
	return os.Getenv("EVENTS_FILE")
}

func InitEvents() {
	if !eventsOn.Load() {
		return
	}
	// One stream per run: stale lines from a previous run would pollute capture.
	var err error
	eventsFile, err = os.OpenFile(Path(), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		eventsOn.Store(false)
	}
}

func CloseEvents() {
	if eventsFile != nil {
		eventsFile.Close()
	}
}

func EmitEvent(eventType string, data interface{}) {
	if !eventsOn.Load() {
		return
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return
	}
	var generic interface{}
	if err := json.Unmarshal(raw, &generic); err != nil {
		return
	}
	event := Event{
		Type:      eventType,
		Timestamp: time.Now().Format(time.RFC3339Nano),
		Data:      Redact(generic),
	}
	line, err := json.Marshal(event)
	if err != nil {
		return
	}
	eventsMu.Lock()
	defer eventsMu.Unlock()
	if _, err := eventsFile.Write(append(line, '\n')); err != nil && !writeFailed {
		writeFailed = true
		fmt.Fprintf(os.Stderr, "events: cannot write %s: %v\n", Path(), err)
	}
}
