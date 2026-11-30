// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package limit

import (
	"sync"
	"time"
)

// Sampler lets one log line per key through per Interval and counts the
// lines it held back, so that a flood (an attack, a broken device) costs a
// few lines a minute instead of one per request. At most MaxKeys keys are
// tracked (plus one shared overflow key); beyond that, keys that were quiet
// for an Interval are forgotten, and when none can be, every further line
// shares the overflow key. The
// zero value lets one line per key per minute through.
type Sampler struct {
	// Interval between two lines of one key; 0 means one minute.
	Interval time.Duration
	// MaxKeys bounds the table; 0 means DefaultMaxKeys.
	MaxKeys int

	mu sync.Mutex
	m  map[string]*sample
}

type sample struct {
	at         time.Time
	suppressed int
}

// overflowKey is shared by every key that finds the table full.
const overflowKey = "\x00overflow"

// Allow reports whether a line for key may be logged at now, and how many
// lines of the key were held back since the last one let through.
func (s *Sampler) Allow(key string, now time.Time) (ok bool, suppressed int) {
	iv := s.Interval
	if iv <= 0 {
		iv = time.Minute
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]*sample{}
	}
	x, found := s.m[key]
	if !found {
		max := s.MaxKeys
		if max <= 0 {
			max = DefaultMaxKeys
		}
		if len(s.m) >= max {
			for k, v := range s.m {
				if now.Sub(v.at) >= iv && v.suppressed == 0 {
					delete(s.m, k)
				}
			}
		}
		if len(s.m) >= max {
			key = overflowKey
			x, found = s.m[key]
		}
		if !found {
			s.m[key] = &sample{at: now}
			return true, 0
		}
	}
	if now.Sub(x.at) < iv {
		x.suppressed++
		return false, 0
	}
	n := x.suppressed
	x.at, x.suppressed = now, 0
	return true, n
}
