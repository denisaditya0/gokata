package state

import (
	"bytes"
	"testing"
)

func TestConsoleWriterCanBeSwappedAndRestored(t *testing.T) {
	previous := Console()
	defer SetConsole(previous)

	var buf bytes.Buffer
	SetConsole(&buf)
	if Console() != &buf {
		t.Fatal("Console did not return the active writer")
	}
	if _, err := Console().Write([]byte("step")); err != nil || buf.String() != "step" {
		t.Fatalf("write = %q, %v", buf.String(), err)
	}
	SetConsole(nil)
	if Console() == nil {
		t.Fatal("SetConsole(nil) must fall back to stdout")
	}
}
