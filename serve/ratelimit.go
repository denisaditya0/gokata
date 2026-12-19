package serve

import (
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const (
	runRatePerSecond     = 1.0
	runRateBurst         = 5
	rebuildRatePerSecond = 0.1
	rebuildRateBurst     = 3
)

// endpointLimits owns the per-server buckets for expensive write endpoints.
type endpointLimits struct {
	once    sync.Once
	run     *tokenBucket
	rebuild *tokenBucket
}

func (l *endpointLimits) init() {
	l.once.Do(func() {
		l.run = newTokenBucket(runRatePerSecond, runRateBurst)
		l.rebuild = newTokenBucket(rebuildRatePerSecond, rebuildRateBurst)
	})
}

func (l *endpointLimits) allowRun() (bool, time.Duration) {
	l.init()
	return l.run.allow()
}

func (l *endpointLimits) allowRebuild() (bool, time.Duration) {
	l.init()
	return l.rebuild.allow()
}

// tokenBucket is a small in-process rate limiter: burst tokens up front, then
// steady refill. The clock is injectable so tests do not sleep.
type tokenBucket struct {
	mu     sync.Mutex
	rate   float64
	burst  float64
	tokens float64
	last   time.Time
	now    func() time.Time
}

func newTokenBucket(ratePerSecond float64, burst int) *tokenBucket {
	return newTokenBucketAt(ratePerSecond, burst, time.Now)
}

func newTokenBucketAt(ratePerSecond float64, burst int, now func() time.Time) *tokenBucket {
	if ratePerSecond <= 0 {
		ratePerSecond = 1
	}
	if burst < 1 {
		burst = 1
	}
	return &tokenBucket{
		rate:   ratePerSecond,
		burst:  float64(burst),
		tokens: float64(burst),
		last:   now(),
		now:    now,
	}
}

// allow takes one token when available and reports how long until one will
// exist again.
func (b *tokenBucket) allow() (bool, time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	if now.After(b.last) {
		b.tokens += now.Sub(b.last).Seconds() * b.rate
		if b.tokens > b.burst {
			b.tokens = b.burst
		}
		b.last = now
	}
	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	wait := time.Duration(math.Ceil((1 - b.tokens) / b.rate * float64(time.Second)))
	return false, wait
}

func writeRateLimited(w http.ResponseWriter, wait time.Duration, message string) {
	seconds := int(math.Ceil(wait.Seconds()))
	if seconds < 1 {
		seconds = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
	http.Error(w, message, http.StatusTooManyRequests)
}
