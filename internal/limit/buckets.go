// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package limit

import (
	"sync"
	"time"
)

// DefaultMaxKeys bounds the keys a Buckets or Sampler tracks.
const DefaultMaxKeys = 65536

// Buckets keeps one token bucket per key (a client address): a bucket
// holds up to perMinute tokens and refills at perMinute tokens per minute.
// Take spends a token, Empty asks without spending. At most MaxKeys keys
// are tracked; when the table is full and no bucket can be forgotten (a
// full bucket carries no information), new keys are not limited. The zero
// value is ready to use; time comes from the caller (a fake clock in tests).
type Buckets struct {
	// MaxKeys bounds the table; 0 means DefaultMaxKeys.
	MaxKeys int

	mu     sync.Mutex
	m      map[string]*bucket
	pruned time.Time
}

type bucket struct {
	tokens float64
	at     time.Time
}

// level returns the bucket's tokens at now, refilled since its last change.
func (k *bucket) level(perMinute int, now time.Time) float64 {
	t := k.tokens
	if d := now.Sub(k.at); d > 0 {
		t += d.Minutes() * float64(perMinute)
	}
	return min(t, float64(perMinute))
}

// Take spends one token of key at now and reports whether one was left.
// perMinute <= 0 disables the limit (always true).
func (b *Buckets) Take(key string, perMinute int, now time.Time) bool {
	if perMinute <= 0 {
		return true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	k, ok := b.m[key]
	if !ok {
		if !b.room(perMinute, now) {
			return true
		}
		k = &bucket{tokens: float64(perMinute), at: now}
		b.m[key] = k
	}
	t := k.level(perMinute, now)
	if t < 1 {
		k.tokens, k.at = t, now
		return false
	}
	k.tokens, k.at = t-1, now
	return true
}

// Empty reports whether key has spent its tokens: fewer than one is left
// at now. perMinute <= 0 disables the limit (always false).
func (b *Buckets) Empty(key string, perMinute int, now time.Time) bool {
	if perMinute <= 0 {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	k, ok := b.m[key]
	return ok && k.level(perMinute, now) < 1
}

// room makes room for one more key, forgetting full buckets at most once a
// second; false when the table stays full.
func (b *Buckets) room(perMinute int, now time.Time) bool {
	if b.m == nil {
		b.m = map[string]*bucket{}
	}
	max := b.MaxKeys
	if max <= 0 {
		max = DefaultMaxKeys
	}
	if len(b.m) < max {
		return true
	}
	if now.Sub(b.pruned) < time.Second {
		return false
	}
	b.pruned = now
	for key, k := range b.m {
		if k.level(perMinute, now) >= float64(perMinute) {
			delete(b.m, key)
		}
	}
	return len(b.m) < max
}

// Len returns the number of tracked keys.
func (b *Buckets) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.m)
}
