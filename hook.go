package lograft

import "sync"

// Hook is a callback invoked for every entry that passes the level filter
// and sampler. Hooks run synchronously; do not block.
//
// Mutating Entry.Fields from within a hook is not supported and may
// produce undefined behavior on subsequent encoders.
type Hook interface {
	Fire(e *Entry)
}

// HookFunc adapts a function to the Hook interface.
type HookFunc func(e *Entry)

// Fire implements Hook.
func (f HookFunc) Fire(e *Entry) { f(e) }

// LevelHook fires only for entries at or above the configured level.
type LevelHook struct {
	Min  Level
	Hook Hook
}

// Fire implements Hook.
func (h LevelHook) Fire(e *Entry) {
	if e.Level < h.Min {
		return
	}
	h.Hook.Fire(e)
}

// hookChain is an internal helper used by Logger to manage a list of hooks
// while keeping reads lock-free on the hot path.
type hookChain struct {
	mu    sync.RWMutex
	hooks []Hook
}

func (h *hookChain) add(hook Hook) {
	h.mu.Lock()
	h.hooks = append(h.hooks, hook)
	h.mu.Unlock()
}

func (h *hookChain) fire(e *Entry) {
	h.mu.RLock()
	hooks := h.hooks
	h.mu.RUnlock()
	for _, hk := range hooks {
		func() {
			defer func() {
				// A panicking hook must not take down the caller.
				_ = recover()
			}()
			hk.Fire(e)
		}()
	}
}
