// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package limit

import (
	"context"
	"sync"
)

// Budget is a weighted semaphore (bytes of request bodies, concurrent large
// reads) whose capacity is passed to every Acquire, so that it follows a
// runtime setting without a restart. Waiters are served in arrival order.
// The zero value is ready to use.
type Budget struct {
	mu      sync.Mutex
	used    int64
	cap     int64 // capacity passed to the latest Acquire
	waiters []*waiter
}

type waiter struct {
	n     int64
	ready chan struct{}
}

// Acquire reserves n units of a budget of capacity units and returns the
// function that gives them back (safe to call more than once). n is
// clamped to capacity, so a single request larger than the budget still
// runs, alone. With capacity or n at most 0 nothing is reserved. When ctx
// ends before the units are free, Acquire returns ctx's error and reserves
// nothing.
func (b *Budget) Acquire(ctx context.Context, n, capacity int64) (release func(), err error) {
	if capacity <= 0 || n <= 0 {
		return func() {}, nil
	}
	n = min(n, capacity)
	b.mu.Lock()
	b.cap = capacity
	if len(b.waiters) == 0 && (b.used == 0 || b.used+n <= capacity) {
		b.used += n
		b.mu.Unlock()
		return b.releaser(n), nil
	}
	w := &waiter{n: n, ready: make(chan struct{})}
	b.waiters = append(b.waiters, w)
	b.mu.Unlock()
	select {
	case <-w.ready:
		return b.releaser(n), nil
	case <-ctx.Done():
	}
	b.mu.Lock()
	select {
	case <-w.ready: // granted while ctx ended
		b.used -= n
	default:
		for i, x := range b.waiters {
			if x == w {
				b.waiters = append(b.waiters[:i], b.waiters[i+1:]...)
				break
			}
		}
	}
	b.grant()
	b.mu.Unlock()
	return nil, ctx.Err()
}

func (b *Budget) releaser(n int64) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			b.mu.Lock()
			b.used -= n
			b.grant()
			b.mu.Unlock()
		})
	}
}

// grant admits waiters in order while they fit; a waiter always fits into
// an idle budget, even when the capacity has shrunk below its size.
func (b *Budget) grant() {
	for len(b.waiters) > 0 {
		w := b.waiters[0]
		if b.used > 0 && b.used+w.n > b.cap {
			return
		}
		b.used += w.n
		close(w.ready)
		b.waiters[0] = nil
		b.waiters = b.waiters[1:]
	}
}

// InUse returns the units reserved at the moment.
func (b *Budget) InUse() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.used
}

// Waiting returns the number of callers waiting in Acquire.
func (b *Budget) Waiting() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.waiters)
}
