package executor

import "sync"

// maxCapturedOutput bounds each captured stream. The tail is kept because the
// useful part of a noisy suite's output is its end: a panic, a goroutine dump,
// the failing assertion.
const maxCapturedOutput = 64 << 10

// tailBuffer keeps at most max trailing bytes and counts every byte written,
// so a chatty suite cannot grow executor memory without bound.
type tailBuffer struct {
	mu     sync.Mutex
	buf    []byte
	max    int
	totalN int64
}

func newTailBuffer(max int) *tailBuffer {
	if max <= 0 {
		max = maxCapturedOutput
	}
	return &tailBuffer{max: max}
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.totalN += int64(len(p))
	if len(p) >= b.max {
		b.buf = append(b.buf[:0], p[len(p)-b.max:]...)
		return len(p), nil
	}
	if over := len(b.buf) + len(p) - b.max; over > 0 {
		b.buf = b.buf[over:]
	}
	b.buf = append(b.buf, p...)
	return len(p), nil
}

// Bytes returns a copy of the retained tail.
func (b *tailBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.buf...)
}

// Len reports every byte written, not just the retained tail.
func (b *tailBuffer) Len() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.totalN
}
