package events

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestAppendTruncateAndMerge(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "events.jsonl")
	part := base + ".2"
	if err := Truncate(base); err != nil {
		t.Fatal(err)
	}
	if err := Append(base, EventSuiteStart, map[string]any{"mode": "real"}); err != nil {
		t.Fatal(err)
	}
	if err := Append(part, EventScenarioStart, map[string]any{"name": "Login"}); err != nil {
		t.Fatal(err)
	}
	if err := Merge(base); err != nil {
		t.Fatal(err)
	}
	records, err := ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 || records[0].Type != EventSuiteStart || records[1].Type != EventScenarioStart {
		t.Errorf("merged records = %+v", records)
	}
	if _, err := os.Stat(part); !os.IsNotExist(err) {
		t.Errorf("part file was not removed: %v", err)
	}
}

func TestMergeWithoutPartsLeavesStreamAlone(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "events.jsonl")
	if err := Truncate(base); err != nil {
		t.Fatal(err)
	}
	if err := Append(base, EventSuiteStart, map[string]any{"mode": "real"}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := Merge(base); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Errorf("serial merge rewrote the stream:\n before %s\n after  %s", before, after)
	}
}

func TestStreamPathRunnerOwnedSuffixesInParallel(t *testing.T) {
	oldArgs := os.Args
	defer func() { os.Args = oldArgs }()
	path := filepath.Join(t.TempDir(), "events.jsonl")
	t.Setenv("GOKATA_EVENTS_FILE", path)
	t.Setenv("GOKATA_EVENTS_OWNER", "runner")

	os.Args = []string{"suite", "--ginkgo.parallel.process=3"}
	if want := path + ".3"; streamPath() != want {
		t.Errorf("runner-owned parallel streamPath = %q, want %q", streamPath(), want)
	}

	os.Args = []string{"suite"}
	if got := streamPath(); got != path {
		t.Errorf("serial runner-owned streamPath = %q, want %q", got, path)
	}
}

func TestResetRemovesWorkerParts(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "events.jsonl")
	if err := os.WriteFile(base, []byte("stale\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(base+".2", []byte("stale\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := Reset(base); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(base); err != nil || len(data) != 0 {
		t.Errorf("base after reset = %q, %v", data, err)
	}
	if _, err := os.Stat(base + ".2"); !os.IsNotExist(err) {
		t.Errorf("part file survived reset: %v", err)
	}
}

func TestStreamPathDoesNotDoubleSuffix(t *testing.T) {
	t.Setenv("GOKATA_EVENTS_OWNER", "auto")
	oldArgs := os.Args
	defer func() { os.Args = oldArgs }()
	os.Args = []string{"suite", "--ginkgo.parallel.process=2"}

	t.Setenv("GOKATA_EVENTS_FILE", filepath.Join(t.TempDir(), "events.jsonl"))
	if want := Path() + ".2"; streamPath() != want {
		t.Errorf("streamPath = %q, want %q", streamPath(), want)
	}
	t.Setenv("GOKATA_EVENTS_FILE", Path()+".2")
	if got := streamPath(); got != Path() {
		t.Errorf("streamPath doubled suffix: %q", got)
	}
}

func TestConcurrentEmitSelfInitializesOnce(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.jsonl")
	t.Setenv("GOKATA_EVENTS_FILE", path)
	t.Setenv("GOKATA_EVENTS_OWNER", "auto")
	CloseEvents()
	eventsMu.Lock()
	eventsClosed.Store(false)
	eventsMu.Unlock()

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				EmitEvent(EventStep, map[string]any{"i": i, "j": j})
			}
		}(i)
	}
	wg.Wait()
	CloseEvents()

	records, err := ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 80 {
		t.Errorf("records = %d, want 80", len(records))
	}
}

func TestEmitWithoutInitAndRunnerOwner(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.jsonl")
	t.Setenv("GOKATA_EVENTS_FILE", path)
	t.Setenv("GOKATA_EVENTS_OWNER", "runner")
	CloseEvents()
	eventsClosed.Store(false)

	// The runner owns suite boundaries; a client hook emitting them is ignored.
	EmitEvent(EventSuiteStart, nil)
	EmitEvent(EventSuiteEnd, nil)
	EmitEvent(EventScenarioStart, map[string]any{"name": "Login"})
	CloseEvents()

	records, err := ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Type != EventScenarioStart {
		t.Errorf("records = %+v", records)
	}
}
