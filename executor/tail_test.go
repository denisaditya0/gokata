package executor

import (
	"strings"
	"sync"
	"testing"
)

func TestTailBufferKeepsLastBytes(t *testing.T) {
	b := newTailBuffer(8)
	if _, err := b.Write([]byte("abcdefghij")); err != nil {
		t.Fatal(err)
	}
	if got := string(b.Bytes()); got != "cdefghij" {
		t.Errorf("tail = %q, want cdefghij", got)
	}
	if b.Len() != 10 {
		t.Errorf("Len = %d, want 10", b.Len())
	}
	_, _ = b.Write([]byte("XY"))
	if got := string(b.Bytes()); got != "efghijXY" {
		t.Errorf("tail = %q, want efghijXY", got)
	}
	_, _ = b.Write([]byte(strings.Repeat("z", 20)))
	if got := b.Bytes(); len(got) != 8 || string(got) != "zzzzzzzz" {
		t.Errorf("tail = %q, want 8 z bytes", got)
	}
}

func TestTailBufferConcurrentWrites(t *testing.T) {
	b := newTailBuffer(1024)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_, _ = b.Write([]byte("0123456789"))
			}
		}()
	}
	wg.Wait()
	if b.Len() != 8000 {
		t.Errorf("Len = %d, want 8000", b.Len())
	}
	if len(b.Bytes()) != 1024 {
		t.Errorf("tail size = %d, want 1024", len(b.Bytes()))
	}
}
