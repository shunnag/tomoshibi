// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import (
	"crypto/sha256"
	"strconv"
	"sync"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/limit"
)

// keyWarnPerMinute is the rate of wrong keys from one client above which a
// warning is logged while the throttle is off.
const keyWarnPerMinute = 60

// The failed-key throttle (ingest.failed_key_throttle) counts requests
// rejected for a missing or wrong key per client address and channel
// (per address for the user-key calls, which name no channel), in a token
// bucket of N failures per minute. Many devices can share one address
// (a company NAT), so the throttle never refuses a valid key: when a pair
// has used up its budget, only a request that repeats one of the pair's
// recent wrong credentials exactly is answered 403 without a store lookup;
// any other request is checked as usual. A misconfigured device therefore
// costs one lookup per refilled token, and neither its channel's other
// devices nor other channels at the same address are affected.

// keyScope names the bucket of a request: the client address and the
// channel, or the address alone for the user-key calls (ch 0).
func keyScope(source string, ch int64) string {
	if ch == 0 {
		return source + " user"
	}
	return source + " ch " + strconv.FormatInt(ch, 10)
}

// credentialDigest identifies the credentials a request presented. kind
// separates write keys, read credentials and user keys.
func credentialDigest(kind string, params ...Param) [16]byte {
	h := sha256.New()
	h.Write([]byte(kind))
	for _, p := range params {
		if !p.Present {
			h.Write([]byte{0})
			continue
		}
		h.Write([]byte{1})
		for _, s := range []string{p.Raw, p.Value} {
			h.Write([]byte(strconv.Itoa(len(s))))
			h.Write([]byte{':'})
			h.Write([]byte(s))
		}
	}
	var out [16]byte
	copy(out[:], h.Sum(nil))
	return out
}

// writeKeyDigest identifies a presented write key (nil = none).
func writeKeyDigest(key *string) [16]byte {
	if key == nil {
		return credentialDigest("write", Param{})
	}
	return credentialDigest("write", Param{Present: true, Raw: *key, Value: *key})
}

// refusedMax is the number of distinct wrong credentials remembered per
// pair; refusedTTL is how long one is remembered after its last failure.
const (
	refusedMax = 4
	refusedTTL = time.Minute
)

// refusedKeys remembers the recent wrong credentials of each pair. At most
// limit.DefaultMaxKeys pairs are tracked; when the table is full, stale
// pairs are forgotten (at most once a second) and otherwise new pairs are
// not remembered (they are then always looked up).
type refusedKeys struct {
	mu     sync.Mutex
	m      map[string]*refused
	pruned time.Time
}

type refused struct {
	digests [refusedMax][16]byte
	n       int // used entries
	next    int // entry replaced next
	at      time.Time
}

func (r *refusedKeys) has(scope string, d [16]byte, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.m[scope]
	if !ok || now.Sub(e.at) > refusedTTL {
		return false
	}
	for i := 0; i < e.n; i++ {
		if e.digests[i] == d {
			return true
		}
	}
	return false
}

func (r *refusedKeys) add(scope string, d [16]byte, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.m == nil {
		r.m = map[string]*refused{}
	}
	e, ok := r.m[scope]
	if !ok {
		if len(r.m) >= limit.DefaultMaxKeys {
			if now.Sub(r.pruned) < time.Second {
				return
			}
			r.pruned = now
			for k, x := range r.m {
				if now.Sub(x.at) > refusedTTL {
					delete(r.m, k)
				}
			}
			if len(r.m) >= limit.DefaultMaxKeys {
				return
			}
		}
		e = &refused{}
		r.m[scope] = e
	}
	if now.Sub(e.at) > refusedTTL {
		e.n, e.next = 0, 0
	}
	e.at = now
	for i := 0; i < e.n; i++ {
		if e.digests[i] == d {
			return
		}
	}
	e.digests[e.next] = d
	e.next = (e.next + 1) % refusedMax
	e.n = min(e.n+1, refusedMax)
}

// throttled reports whether a request from source for channel ch (0: a
// user-key call) that presents the credentials digest is answered 403
// without a store lookup: the pair has used up its wrong-key budget and
// these exact credentials failed for it within the last minute. An
// unknown source is never throttled.
func (d *DeviceService) throttled(source string, ch int64, digest [16]byte, at time.Time) bool {
	n := int(d.settings.Settings().Int(config.KeyIngestFailedKeyThrottle))
	if n <= 0 || source == "" {
		return false
	}
	scope := keyScope(source, ch)
	return d.failedKeys.Empty(scope, n, at) && d.refusedKeys.has(scope, digest, at)
}

// keyFailed records a request rejected for a missing or wrong key (write,
// read or user key) from source for channel ch (0: a user-key call). When
// the pair's failures reach the per-minute rate (the throttle's, or
// keyWarnPerMinute while it is off) a warning is logged, at most once a
// minute per pair.
func (d *DeviceService) keyFailed(source string, ch int64, digest [16]byte, at time.Time) {
	if source == "" {
		return
	}
	n := int(d.settings.Settings().Int(config.KeyIngestFailedKeyThrottle))
	rate := n
	if rate <= 0 {
		rate = keyWarnPerMinute
	}
	scope := keyScope(source, ch)
	d.failedKeys.Take(scope, rate, at)
	if n > 0 {
		d.refusedKeys.add(scope, digest, at)
	}
	if !d.failedKeys.Empty(scope, rate, at) {
		return
	}
	if ok, suppressed := d.keyWarn.Allow(scope, at); ok {
		args := []any{"source", source}
		if ch != 0 {
			args = append(args, "channel", ch)
		}
		d.log.Warn("repeated wrong keys from one client", append(args, "per_minute", rate,
			"throttled", n > 0, "suppressed", suppressed)...)
	}
}
