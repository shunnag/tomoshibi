// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package auth

import (
	"sync"
	"time"
)

// Throttle slows down repeated failures per key (an account or a source
// address) with growing delays and no hard lockout (DESIGN 11.2): the first
// free failures cost nothing, every further failure doubles the wait,
// starting at base and capped at max. A key is forgotten forget after its
// last failure. At most limit keys are kept; when the table is full the
// stalest key is dropped, so memory stays bounded under a flood of
// distinct keys.
type Throttle struct {
	clock  Clock
	free   int
	base   time.Duration
	max    time.Duration
	forget time.Duration
	limit  int
	// --- last-auth: a count that fades ---
	// leak, when set, forgets one failure every leak, also while failures
	// go on; ceiling, when set, bounds the count.
	leak    time.Duration
	ceiling int
	// --- end last-auth ---

	mu   sync.Mutex
	keys map[string]*throttleEntry
}

type throttleEntry struct {
	failures int
	last     time.Time
	until    time.Time
	drained  time.Time // leak: failures have leaked out up to this time
}

// NewThrottle returns a throttle that allows free failures per key before
// delays start (1 s, 2 s, 4 s ... up to 15 min); keys are forgotten one
// hour after their last failure.
func NewThrottle(clock Clock, free int) *Throttle {
	return &Throttle{clock: clock, free: free, base: time.Second, max: 15 * time.Minute,
		forget: time.Hour, limit: 10000, keys: map[string]*throttleEntry{}}
}

// Wait returns how long key must still wait before its next attempt; 0
// means it may try now.
func (t *Throttle) Wait(key string) time.Duration {
	now := t.clock.Now()
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.keys[key]
	if !ok {
		return 0
	}
	if now.Sub(e.last) >= t.forget {
		delete(t.keys, key)
		return 0
	}
	t.drain(e, now) // --- last-auth ---
	if e.failures <= t.free {
		return 0
	}
	if d := e.until.Sub(now); d > 0 {
		return d
	}
	return 0
}

// Fail records a failed attempt of key and returns the number of its
// failures not yet forgotten.
func (t *Throttle) Fail(key string) int {
	now := t.clock.Now()
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.keys[key]
	if ok && now.Sub(e.last) >= t.forget {
		ok = false
	}
	if !ok {
		if len(t.keys) >= t.limit {
			t.evict(now)
		}
		e = &throttleEntry{drained: now}
		t.keys[key] = e
	}
	// --- last-auth ---
	t.drain(e, now)
	if e.failures++; t.ceiling > 0 && e.failures > t.ceiling {
		e.failures = t.ceiling
	}
	// --- end last-auth ---
	e.last = now
	if over := e.failures - t.free; over > 0 {
		d := t.max
		if over <= 30 && t.base<<(over-1) < t.max {
			d = t.base << (over - 1)
		}
		e.until = now.Add(d)
	}
	return e.failures
}

// --- last-auth ---

// drain forgets the failures of e that leaked out by now (leak set).
func (t *Throttle) drain(e *throttleEntry, now time.Time) {
	if t.leak <= 0 {
		return
	}
	n := now.Sub(e.drained) / t.leak
	switch {
	case n <= 0:
	case n >= time.Duration(e.failures):
		e.failures, e.drained = 0, now
	default:
		e.failures -= int(n)
		e.drained = e.drained.Add(n * t.leak)
	}
}

// --- end last-auth ---

// Reset forgets key (after a successful attempt).
func (t *Throttle) Reset(key string) {
	t.mu.Lock()
	delete(t.keys, key)
	t.mu.Unlock()
}

// evict drops forgotten keys and, when none was forgotten, the stalest one.
func (t *Throttle) evict(now time.Time) {
	var stalest string
	var oldest time.Time
	for k, e := range t.keys {
		if now.Sub(e.last) >= t.forget {
			delete(t.keys, k)
			continue
		}
		if stalest == "" || e.last.Before(oldest) {
			stalest, oldest = k, e.last
		}
	}
	if len(t.keys) >= t.limit && stalest != "" {
		delete(t.keys, stalest)
	}
}
