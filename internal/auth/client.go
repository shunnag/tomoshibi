// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package auth

import (
	"net/netip"
	"sync"
	"time"
)

// --- last-auth: client prefixes, known clients and rates ---

// sourcePrefix is the throttle key of a client address: the /64 of an IPv6
// address (a subscriber usually holds a whole /64 and can take a new
// address of it for every request) and the full address for IPv4. A
// source that is not an IP address (in-process pipes) stays as it is.
// Only the throttles use it; sessions keep the full address.
func sourcePrefix(source string) string {
	a, err := netip.ParseAddr(source)
	if err != nil {
		return source
	}
	a = a.Unmap().WithZone("")
	if a.Is4() {
		return a.String()
	}
	p, err := a.Prefix(64)
	if err != nil {
		return a.String()
	}
	return p.String()
}

// Known clients of the account-wide login throttle: the prefixes from
// which an account started a session (a successful login, the setup, an
// activation or an accepted invitation) or redeemed a reset link
// (Service.mailboxProven) are remembered for knownFor, at
// most knownPerAccount per account and knownAccounts accounts. The live
// sessions of the account are consulted too (Service.knownClient), so the
// networks the owner uses survive a restart.
const (
	knownFor        = 30 * 24 * time.Hour
	knownPerAccount = 8
	knownAccounts   = 10000
)

type knownPrefix struct {
	prefix string
	at     time.Time
}

type knownClients struct {
	mu sync.Mutex
	m  map[int64][]knownPrefix // newest first
}

// remember records that userID started a session from prefix at now.
func (k *knownClients) remember(userID int64, prefix string, now time.Time) {
	if userID == 0 || prefix == "" {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.m == nil {
		k.m = map[int64][]knownPrefix{}
	}
	list, ok := k.m[userID]
	if !ok && len(k.m) >= knownAccounts {
		k.evict(now)
	}
	out := []knownPrefix{{prefix: prefix, at: now}}
	for _, x := range list {
		if x.prefix != prefix && now.Sub(x.at) < knownFor && len(out) < knownPerAccount {
			out = append(out, x)
		}
	}
	k.m[userID] = out
}

// knows reports whether userID started a session from prefix within
// knownFor before now.
func (k *knownClients) knows(userID int64, prefix string, now time.Time) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, x := range k.m[userID] {
		if x.prefix == prefix && now.Sub(x.at) < knownFor {
			return true
		}
	}
	return false
}

// evict drops the accounts whose entries are all forgotten and, when none
// is, the account whose newest entry is the oldest.
func (k *knownClients) evict(now time.Time) {
	var stalest int64
	var oldest time.Time
	for id, list := range k.m {
		if len(list) == 0 || now.Sub(list[0].at) >= knownFor {
			delete(k.m, id)
			continue
		}
		if stalest == 0 || list[0].at.Before(oldest) {
			stalest, oldest = id, list[0].at
		}
	}
	if len(k.m) >= knownAccounts && stalest != 0 {
		delete(k.m, stalest)
	}
}

// rate allows n events per key and period: a token bucket per key that
// holds n tokens and refills at n per period. Unlike Throttle, which
// counts failures until an hour without one, a steady use below the rate
// is never delayed. At most limit keys are kept; a full table first drops
// the full buckets (they carry no information), then the stalest.
type rate struct {
	clock Clock
	n     float64
	per   time.Duration
	limit int

	mu sync.Mutex
	m  map[string]*rateBucket
}

type rateBucket struct {
	tokens float64
	at     time.Time
}

func newRate(clock Clock, n int, per time.Duration) *rate {
	return &rate{clock: clock, n: float64(n), per: per, limit: 10000, m: map[string]*rateBucket{}}
}

// level returns the tokens of b at now.
func (r *rate) level(b *rateBucket, now time.Time) float64 {
	t := b.tokens
	if d := now.Sub(b.at); d > 0 {
		t += r.n * float64(d) / float64(r.per)
	}
	return min(t, r.n)
}

// Wait returns how long key must wait for its next event; 0 means now.
func (r *rate) Wait(key string) time.Duration {
	now := r.clock.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.m[key]
	if !ok {
		return 0
	}
	t := r.level(b, now)
	if t >= 1 {
		return 0
	}
	return max(time.Second, time.Duration((1-t)*float64(r.per)/r.n))
}

// Take spends one token of key (an event happened).
func (r *rate) Take(key string) {
	now := r.clock.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.m[key]
	if !ok {
		if len(r.m) >= r.limit {
			r.evict(now)
		}
		b = &rateBucket{tokens: r.n, at: now}
		r.m[key] = b
	}
	b.tokens, b.at = max(0, r.level(b, now)-1), now
}

func (r *rate) evict(now time.Time) {
	var stalest string
	var oldest time.Time
	for k, b := range r.m {
		if r.level(b, now) >= r.n {
			delete(r.m, k)
			continue
		}
		if stalest == "" || b.at.Before(oldest) {
			stalest, oldest = k, b.at
		}
	}
	if len(r.m) >= r.limit && stalest != "" {
		delete(r.m, stalest)
	}
}

// --- end last-auth ---
