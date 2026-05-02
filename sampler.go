package lograft

import (
	"sync"
	"sync/atomic"
	"time"
)

// Sampler decides whether a candidate entry at the given level should be
// emitted. Sampler implementations must be safe for concurrent use.
type Sampler interface {
	// Sample returns true if the entry should be emitted, false to drop.
	Sample(level Level) bool
}

// EveryN samples one out of every N entries (per level), regardless of
// rate. The first entry after a reset is always emitted.
type EveryN struct {
	n       uint64
	counter atomic.Uint64
}

// NewEveryN returns a sampler that emits 1 of every n entries. n <= 1
// disables sampling (every entry passes).
func NewEveryN(n uint64) *EveryN {
	return &EveryN{n: n}
}

// Sample implements Sampler.
func (s *EveryN) Sample(_ Level) bool {
	if s.n <= 1 {
		return true
	}
	c := s.counter.Add(1)
	return c%s.n == 1
}

// TokenBucket is a classic token-bucket rate limiter. Tokens accumulate
// at `rate` per second up to `burst`; each Sample call consumes one
// token, returning false when the bucket is empty.
type TokenBucket struct {
	mu     sync.Mutex
	rate   float64
	burst  float64
	tokens float64
	last   time.Time
}

// NewTokenBucket returns a TokenBucket with the given burst capacity and
// refill rate (tokens per second).
func NewTokenBucket(burst, ratePerSec float64) *TokenBucket {
	return &TokenBucket{
		rate:   ratePerSec,
		burst:  burst,
		tokens: burst,
		last:   time.Now(),
	}
}

// Sample implements Sampler.
func (t *TokenBucket) Sample(_ Level) bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := time.Now()
	elapsed := now.Sub(t.last).Seconds()
	t.tokens += elapsed * t.rate
	if t.tokens > t.burst {
		t.tokens = t.burst
	}
	t.last = now

	if t.tokens >= 1 {
		t.tokens -= 1
		return true
	}
	return false
}

// PerLevelSampler applies different samplers per level. Levels without an
// explicit entry pass through unsampled.
type PerLevelSampler struct {
	levels map[Level]Sampler
}

// NewPerLevelSampler builds a PerLevelSampler from a map.
func NewPerLevelSampler(m map[Level]Sampler) *PerLevelSampler {
	return &PerLevelSampler{levels: m}
}

// Sample implements Sampler.
func (p *PerLevelSampler) Sample(level Level) bool {
	s, ok := p.levels[level]
	if !ok {
		return true
	}
	return s.Sample(level)
}
