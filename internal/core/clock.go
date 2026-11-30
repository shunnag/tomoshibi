// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import (
	"sync"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
)

// Clock supplies the current time. Every time-dependent rule (arrival time,
// day counter, intervals, monitors) reads it so that tests and compatibility
// vectors can control time.
type Clock interface {
	Now() time.Time
}

// SystemClock is the real clock.
type SystemClock struct{}

// Now implements Clock.
func (SystemClock) Now() time.Time { return time.Now() }

// FakeClock is a manually advanced clock for tests and in-process vectors.
type FakeClock struct {
	mu sync.Mutex
	t  time.Time
}

// NewFakeClock returns a clock stopped at t.
func NewFakeClock(t time.Time) *FakeClock { return &FakeClock{t: t} }

// Now implements Clock.
func (c *FakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

// Set moves the clock to t.
func (c *FakeClock) Set(t time.Time) {
	c.mu.Lock()
	c.t = t
	c.mu.Unlock()
}

// Advance moves the clock forward by d.
func (c *FakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// SettingsSource returns the current runtime settings. Implementations
// cache the stored values and refresh them when the admin changes a
// setting; a returned Snapshot never changes.
type SettingsSource interface {
	Settings() config.Snapshot
}

// StaticSettings is a SettingsSource that always returns one snapshot.
type StaticSettings struct{ S config.Snapshot }

// Settings implements SettingsSource.
func (s StaticSettings) Settings() config.Snapshot { return s.S }
