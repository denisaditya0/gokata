// Package events emits the NDJSON event stream (suite → scenario → step →
// http → assertion, plus produces/requires dataflow edges). It is the
// integration surface for the live console, the scanner and future sinks.
package events

import (
	"encoding/json"
	"os"
	"sync"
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

var (
	eventsFile *os.File
	eventsMu   sync.Mutex
	eventsOn   = Path() != ""
)

// Path returns the NDJSON destination: GOKATA_EVENTS_FILE, then legacy EVENTS_FILE.
func Path() string {
	if p := os.Getenv("GOKATA_EVENTS_FILE"); p != "" {
		return p
	}
	return os.Getenv("EVENTS_FILE")
}

func InitEvents() {
	if !eventsOn {
		return
	}
	var err error
	eventsFile, err = os.OpenFile(Path(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		eventsOn = false
	}
}

func CloseEvents() {
	if eventsFile != nil {
		eventsFile.Close()
	}
}

func EmitEvent(eventType string, data interface{}) {
	if !eventsOn {
		return
	}
	eventsMu.Lock()
	defer eventsMu.Unlock()

	event := Event{
		Type:      eventType,
		Timestamp: time.Now().Format(time.RFC3339Nano),
		Data:      data,
	}
	line, _ := json.Marshal(event)
	eventsFile.Write(append(line, '\n'))
}
