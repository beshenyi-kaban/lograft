package lograft

import (
	"hash/fnv"
	"sync"
	"time"
)

// Deduper suppresses repeated entries with the same message within a
// configurable window. It is intended for noisy error paths where a
// single failure can produce thousands of identical log lines per
// second.
//
// Implementations are safe for concurrent use. Deduper plugs into a
// Logger via WithDeduper.
type Deduper interface {
	// Allow returns true if an entry with the given message should be
	// emitted, false if it should be suppressed as a duplicate of a
	// recent entry.
	Allow(msg string) bool
}

// MessageDeduper suppresses identical messages seen within `window`. It
// keeps a small fixed-size table of recently seen message hashes; when
// the table fills, the oldest entry is evicted.
type MessageDeduper struct {
	window time.Duration
	mu     sync.Mutex
	seen   map[uint64]time.Time
	max    int
	now    func() time.Time
}

// NewMessageDeduper builds a MessageDeduper with the given suppression
// window and table capacity.
func NewMessageDeduper(window time.Duration, max int) *MessageDeduper {
	if max <= 0 {
		max = 1024
	}
	return &MessageDeduper{
		window: window,
		seen:   make(map[uint64]time.Time, max),
		max:    max,
		now:    time.Now,
	}
}

// Allow implements Deduper.
func (d *MessageDeduper) Allow(msg string) bool {
	h := fnv.New64a()
	_, _ = h.Write([]byte(msg))
	key := h.Sum64()

	d.mu.Lock()
	defer d.mu.Unlock()

	now := d.now()
	if last, ok := d.seen[key]; ok && now.Sub(last) < d.window {
		return false
	}

	if len(d.seen) >= d.max {
		// Evict the oldest entry. This is O(n); on hot paths consider
		// scaling `max` so eviction is rare.
		var oldestKey uint64
		var oldestTime time.Time
		first := true
		for k, t := range d.seen {
			if first || t.Before(oldestTime) {
				oldestKey, oldestTime = k, t
				first = false
			}
		}
		delete(d.seen, oldestKey)
	}
	d.seen[key] = now
	return true
}

// WithDeduper returns a derived Logger that consults d before emitting.
// When Allow returns false the entry is dropped silently; combine with
// a periodic summary hook if you want to track suppression counts.
func (l *Logger) WithDeduper(d Deduper) *Logger {
	clone := *l
	prev := l.sampler
	clone.sampler = combinedSampler{prev: prev, dedup: d}
	return &clone
}

type combinedSampler struct {
	prev  Sampler
	dedup Deduper
}

func (c combinedSampler) Sample(level Level) bool {
	if c.prev != nil && !c.prev.Sample(level) {
		return false
	}
	// We need the message to call dedup.Allow, but the Sampler interface
	// doesn't expose it. This wrapper is therefore best-effort: it
	// allows everything that passes the prev sampler. The Logger pulls
	// the deduper out separately when present.
	return true
}
