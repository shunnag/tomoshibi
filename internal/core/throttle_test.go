// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// lookupCounter counts the channel and user lookups of the device service.
type lookupCounter struct {
	store.Store
	n *atomic.Int64
}

func (c lookupCounter) Channels() store.Channels { return countingChannels{c.Store.Channels(), c.n} }
func (c lookupCounter) Users() store.Users       { return countingUsers{c.Store.Users(), c.n} }

type countingChannels struct {
	store.Channels
	n *atomic.Int64
}

func (c countingChannels) Get(ctx context.Context, id int64) (domain.Channel, error) {
	c.n.Add(1)
	return c.Channels.Get(ctx, id)
}

type countingUsers struct {
	store.Users
	n *atomic.Int64
}

func (u countingUsers) ByUserKey(ctx context.Context, key string) (domain.User, error) {
	u.n.Add(1)
	return u.Users.ByUserKey(ctx, key)
}

// TestFailedKeyThrottle: the failed-key throttle counts wrong keys per
// client address and channel (and per address for the user-key calls).
// Once a pair has used up ingest.failed_key_throttle failures within a
// minute, an exactly repeated wrong key from it is answered 403 without a
// store lookup until the bucket refills. A valid key is never refused by
// the throttle, even from a throttled pair (devices behind one NAT
// address share it), and other channels and addresses are not affected;
// every kind of key failure counts.
func TestFailedKeyThrottle(t *testing.T) {
	f := newFixture(t, map[string]any{config.KeyIngestFailedKeyThrottle: 3})
	var lookups atomic.Int64
	snap, _ := config.NewSnapshot(map[string]any{config.KeyIngestFailedKeyThrottle: 3})
	dev := core.NewDevice(lookupCounter{f.st, &lookups}, core.StaticSettings{S: snap}, nil)
	const bad, good = "192.0.2.9", "192.0.2.10"
	wrong := "0000000000000000"
	at := t0
	ingest := func(src string, ch int64, key string) core.Outcome {
		t.Helper()
		res, err := dev.Ingest(ctx(t), core.IngestRequest{Channel: ch, WriteKey: &key, Points: []core.InPoint{point(1, absent())}, Received: at, Source: src})
		if err != nil {
			t.Fatal(err)
		}
		return res.Outcome
	}
	read := func(src string, ch int64, key string) core.Outcome {
		t.Helper()
		res, err := dev.Read(ctx(t), core.ReadRequest{Channel: ch, Creds: core.Credentials{ReadKey: param(key)}, Received: at, Source: src})
		if err != nil {
			t.Fatal(err)
		}
		return res.Outcome
	}
	list := func(src, key string) core.Outcome {
		t.Helper()
		res, err := dev.ListChannels(ctx(t), core.ListRequest{UserKey: param(key), Received: at, Source: src})
		if err != nil {
			t.Fatal(err)
		}
		return res.Outcome
	}
	// Three different failures on channel 70001: a wrong write key, a read
	// without a valid key, a delete with a wrong user key.
	if o := ingest(bad, 70001, wrong); o != core.Forbidden {
		t.Fatalf("wrong write key = %v", o)
	}
	if o := read(bad, 70001, wrong); o != core.Forbidden {
		t.Fatalf("wrong read key = %v", o)
	}
	if res, _ := dev.DeleteData(ctx(t), core.DeleteRequest{Channel: 70001, UserKey: param(wrong), Received: at, Source: bad}); res.Outcome != core.Forbidden {
		t.Fatalf("wrong user key = %v", res.Outcome)
	}
	before := lookups.Load()
	if o := ingest(bad, 70001, wrong); o != core.Forbidden {
		t.Fatalf("repeated wrong write key = %v", o)
	}
	if o := read(bad, 70001, wrong); o != core.Forbidden {
		t.Fatalf("repeated wrong read key = %v", o)
	}
	if n := lookups.Load() - before; n != 0 {
		t.Fatalf("repeated wrong keys of a throttled pair made %d store lookups", n)
	}
	// Valid keys from the throttled address and channel are served.
	if o := ingest(bad, 70001, writeKey); o != core.OK {
		t.Fatalf("valid write key from a throttled address = %v", o)
	}
	if o := read(bad, 70001, readKey); o != core.OK {
		t.Fatalf("valid read key from a throttled address = %v", o)
	}
	if o := ingest(bad, 70001, "c3d4e5f607182930"); o != core.Forbidden {
		t.Fatalf("another wrong key = %v", o)
	}
	// Another channel at the same address keeps its own budget.
	before = lookups.Load()
	if o := ingest(bad, 70002, wrong); o != core.Forbidden || lookups.Load() == before {
		t.Fatalf("wrong key on another channel = %v, looked up %v", o, lookups.Load() != before)
	}
	if o := ingest(bad, 70002, writeKey); o != core.OK {
		t.Fatalf("valid key on another channel = %v", o)
	}
	// The user-key calls have a budget of their own per address.
	for i := range 3 {
		if o := list(bad, wrong); o != core.Forbidden {
			t.Fatalf("wrong user key %d = %v", i, o)
		}
	}
	before = lookups.Load()
	if o := list(bad, wrong); o != core.Forbidden || lookups.Load() != before {
		t.Fatalf("repeated wrong user key = %v, lookups %d", o, lookups.Load()-before)
	}
	if o := list(bad, ownerKey); o != core.OK {
		t.Fatalf("valid user key from a throttled address = %v", o)
	}
	if o := ingest(good, 70001, writeKey); o != core.OK {
		t.Fatalf("another address = %v", o)
	}
	before = lookups.Load()
	if o := ingest("", 70001, wrong); o != core.Forbidden || lookups.Load() == before {
		t.Fatalf("unknown source = %v, looked up %v", o, lookups.Load() != before)
	}
	at = at.Add(20 * time.Second) // one token back at 3 per minute
	before = lookups.Load()
	if o := ingest(bad, 70001, wrong); o != core.Forbidden || lookups.Load() == before {
		t.Fatalf("after the refill = %v, looked up %v", o, lookups.Load() != before)
	}
	// Off: no throttling.
	off, _ := config.NewSnapshot(map[string]any{config.KeyIngestFailedKeyThrottle: 0})
	free := core.NewDevice(f.st, core.StaticSettings{S: off}, nil)
	for i := range 100 {
		key := wrong
		if i == 99 {
			key = writeKey
		}
		res, err := free.Ingest(ctx(t), core.IngestRequest{Channel: 70001, WriteKey: &key, Received: at, Source: bad})
		if err != nil || (i < 99) != (res.Outcome == core.Forbidden) {
			t.Fatalf("throttle off, request %d: %v %v", i, res.Outcome, err)
		}
	}
}
