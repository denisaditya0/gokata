package events

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Truncate creates a fresh event stream for one run.
func Truncate(path string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	return file.Close()
}

// Reset truncates base and removes per-worker part files, so a run never
// inherits a previous stream.
func Reset(base string) error {
	if err := Truncate(base); err != nil {
		return err
	}
	for i := 2; i <= 256; i++ {
		path := base + "." + strconv.Itoa(i)
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("events: reset %s: %w", path, err)
		}
	}
	return nil
}

// Append writes one event to path without touching process-global state. The
// runner uses it for suite boundaries around the subprocess.
func Append(path, eventType string, data interface{}) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	var generic interface{}
	if err := json.Unmarshal(raw, &generic); err != nil {
		return err
	}
	event := Event{
		Type: eventType, Timestamp: time.Now().Format(time.RFC3339Nano),
		Data: Redact(generic),
	}
	line, err := json.Marshal(event)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.Size()+int64(len(line)+1) > MaxLogBytes {
		return fmt.Errorf("events: %s would exceed %d byte cap", path, MaxLogBytes)
	}
	_, err = file.Write(append(line, '\n'))
	return err
}

// Merge folds Ginkgo per-process event files into base, ordered by timestamp,
// and removes the parts. It is a no-op when no parts exist, so a caller on the
// serial path never rewrites the stream.
func Merge(base string) error {
	paths := []string{base}
	for i := 2; i <= 256; i++ {
		part := base + "." + strconv.Itoa(i)
		if _, err := os.Stat(part); err == nil {
			paths = append(paths, part)
		}
	}
	if len(paths) == 1 {
		return nil
	}
	type entry struct {
		at   time.Time
		text string
	}
	lines := []entry{}
	unread := map[string]bool{}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			unread[path] = true
			continue
		}
		for _, text := range strings.Split(string(raw), "\n") {
			if strings.TrimSpace(text) == "" {
				continue
			}
			var record Record
			if err := json.Unmarshal([]byte(text), &record); err != nil {
				fmt.Fprintf(os.Stderr, "events: merge: skipping malformed line in %s\n", path)
				continue
			}
			at, _ := time.Parse(time.RFC3339Nano, record.Timestamp)
			// Part files can come from older binaries or raw fixture writers;
			// re-redact before folding them into the stored artifact.
			var generic interface{}
			if err := json.Unmarshal(record.Data, &generic); err == nil {
				masked, _ := json.Marshal(Redact(generic))
				record.Data = masked
			}
			clean, err := json.Marshal(record)
			if err != nil {
				continue
			}
			lines = append(lines, entry{at, string(clean)})
		}
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].at.Before(lines[j].at) })
	var merged strings.Builder
	truncated := false
	for _, line := range lines {
		if merged.Len()+len(line.text)+1 > MaxLogBytes {
			truncated = true
			break
		}
		merged.WriteString(line.text + "\n")
	}
	if truncated {
		fmt.Fprintf(os.Stderr, "events: merged log truncated at %d byte cap\n", MaxLogBytes)
	}
	if err := os.WriteFile(base, []byte(merged.String()), 0644); err != nil {
		return err
	}
	for _, path := range paths[1:] {
		if !unread[path] {
			_ = os.Remove(path)
		}
	}
	return nil
}
