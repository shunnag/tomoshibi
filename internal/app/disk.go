// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"log/slog"
	"sync"
	"time"

	"github.com/shunnag/tomoshibi/internal/limit"
)

// diskCheckInterval is how long one free-space measurement is reused.
const diskCheckInterval = time.Second

// diskGuard reports whether the free space of the data volume is below
// storage.min_free_bytes (DESIGN 9.5). The device service then answers
// ingest with 507 instead of filling the volume; reads keep working. The
// measurement is reused for diskCheckInterval, and while the space is low
// a warning is logged at most once a minute. A volume whose free space
// cannot be measured is never reported low.
type diskGuard struct {
	dir  string
	min  uint64
	log  *slog.Logger
	stat func(dir string) (uint64, error) // freeBytes; tests replace it

	mu      sync.Mutex
	checked time.Time
	low     bool
	free    uint64
	warn    limit.Sampler
}

func newDiskGuard(dir string, min int64, log *slog.Logger) *diskGuard {
	g := &diskGuard{dir: dir, log: log, stat: freeBytes}
	if min > 0 {
		g.min = uint64(min)
	}
	return g
}

// Low reports whether ingest must be refused.
func (g *diskGuard) Low() bool {
	if g.min == 0 {
		return false
	}
	now := time.Now()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.checked.IsZero() || now.Sub(g.checked) >= diskCheckInterval {
		g.checked = now
		free, err := g.stat(g.dir)
		g.low, g.free = err == nil && free < g.min, free
	}
	if g.low {
		if ok, n := g.warn.Allow("low", now); ok {
			g.log.Warn("free space on the data volume is below storage.min_free_bytes: ingest answers 507 until space is freed",
				"dir", g.dir, "free_bytes", g.free, "min_free_bytes", g.min, "suppressed", n)
		}
	}
	return g.low
}
