// Package events emits the NDJSON event stream (suite → scenario → step →
// http → assertion, plus produces/requires dataflow edges). It is the
// integration surface for the live console, the scanner and future sinks.
package events

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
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

// MaxLogBytes bounds one NDJSON event log file. Further events are dropped.
const MaxLogBytes = 16 << 20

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

var (
	eventsFile   *os.File
	eventsMu     sync.Mutex
	eventsOn     atomic.Bool
	eventsClosed atomic.Bool
	writeFailed  bool
	eventsBytes  int64
	eventsCapped bool
)

// Path returns the NDJSON destination from GOKATA_EVENTS_FILE.
func Path() string {
	return os.Getenv("GOKATA_EVENTS_FILE")
}

// streamPath gives each Ginkgo worker its own file even when a hand-written
// suite relies on lazy initialization instead of generated hooks.
//
// Runner-owned streams stay on one path: the runner rejects procs > 1
// (serve/server.go, mcp/tools.go), so a single writer is guaranteed. Enabling
// parallel runs there means this suffixing must cover runner mode too.
func streamPath() string {
	base := Path()
	if base == "" || Owner() == "runner" {
		return base
	}
	for _, arg := range os.Args {
		for _, prefix := range []string{"--ginkgo.parallel.process=", "-ginkgo.parallel.process="} {
			if strings.HasPrefix(arg, prefix) {
				if process, err := strconv.Atoi(strings.TrimPrefix(arg, prefix)); err == nil && process > 1 {
					suffix := "." + strconv.Itoa(process)
					// Older generated hooks already set the per-process path.
					if strings.HasSuffix(base, suffix) {
						return base
					}
					return base + suffix
				}
			}
		}
	}
	return base
}

// Owner returns who writes suite boundaries: "runner" (framework) or anything
// else, where a client's suite hooks own them for compatibility.
func Owner() string {
	if owner := os.Getenv("GOKATA_EVENTS_OWNER"); owner != "" {
		return owner
	}
	return "auto"
}

// InitEvents opens the stream explicitly. It is idempotent and safe to call
// from hooks or from lazy initialization on the first event.
func InitEvents() {
	eventsMu.Lock()
	eventsClosed.Store(false)
	eventsMu.Unlock()
	initEvents()
}

func initEvents() {
	path := streamPath()
	if path == "" {
		return
	}
	eventsMu.Lock()
	defer eventsMu.Unlock()
	if eventsOn.Load() || eventsClosed.Load() {
		return
	}
	if eventsFile != nil {
		_ = eventsFile.Close()
		eventsFile = nil
	}
	writeFailed = false
	eventsBytes = 0
	eventsCapped = false
	flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	if Owner() == "runner" {
		// The runner truncated the file and wrote suite_start already.
		flags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
	}
	file, err := os.OpenFile(path, flags, 0644)
	eventsFile = file
	if err == nil {
		if info, statErr := file.Stat(); statErr == nil {
			eventsBytes = info.Size()
		}
	}
	eventsOn.Store(err == nil)
}

func CloseEvents() {
	eventsOn.Store(false)
	eventsClosed.Store(true)
	eventsMu.Lock()
	defer eventsMu.Unlock()
	if eventsFile != nil {
		_ = eventsFile.Close()
		eventsFile = nil
	}
	eventsBytes = 0
	eventsCapped = false
}

func EmitEvent(eventType string, data interface{}) {
	if Owner() == "runner" && (eventType == EventSuiteStart || eventType == EventSuiteEnd) {
		return // the runner owns suite boundaries
	}
	if !eventsOn.Load() {
		initEvents()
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
	if !eventsOn.Load() || eventsFile == nil || eventsCapped {
		return
	}
	lineBytes := int64(len(line) + 1)
	if eventsBytes+lineBytes > MaxLogBytes {
		eventsCapped = true
		fmt.Fprintf(os.Stderr, "events: %s reached %d byte cap; further events dropped\n", Path(), MaxLogBytes)
		return
	}
	n, err := eventsFile.Write(append(line, '\n'))
	if err != nil {
		if !writeFailed {
			writeFailed = true
			fmt.Fprintf(os.Stderr, "events: cannot write %s: %v\n", Path(), err)
		}
		return
	}
	eventsBytes += int64(n)
}
