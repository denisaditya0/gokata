package events

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppendRejectsOverCap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	if err := os.WriteFile(path, nil, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, MaxLogBytes); err != nil {
		t.Fatal(err)
	}
	err := Append(path, EventStep, map[string]any{"x": 1})
	if err == nil || !strings.Contains(err.Error(), "cap") {
		t.Fatalf("append over cap = %v", err)
	}
	info, statErr := os.Stat(path)
	if statErr != nil {
		t.Fatal(statErr)
	}
	if info.Size() != MaxLogBytes {
		t.Errorf("file size = %d after rejected append, want %d", info.Size(), MaxLogBytes)
	}
}

func TestEmitEventStopsAtCap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	if err := os.WriteFile(path, nil, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, MaxLogBytes); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOKATA_EVENTS_FILE", path)
	t.Setenv("GOKATA_EVENTS_OWNER", "runner")
	CloseEvents()
	eventsClosed.Store(false)
	defer func() {
		CloseEvents()
		eventsClosed.Store(false)
		eventsOn.Store(false)
	}()

	EmitEvent(EventStep, map[string]any{"x": 1})
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != MaxLogBytes {
		t.Errorf("file size = %d after capped emit, want %d", info.Size(), MaxLogBytes)
	}
}
