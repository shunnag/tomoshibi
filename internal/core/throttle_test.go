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

// TestFailedKeyThrottle: after ingest.failed_key_throttle wrong keys within
// a minute a client address gets 403 for every key-checked call, without a
// store lookup, until its bucket refills; other addresses are not
// affected; every kind of key failure counts.
func TestFailedKeyThrottle(t *testing.T) {
	f := newFixture(t, map[string]any{config.KeyIngestFailedKeyThrottle: 3})
	var lookups atomic.Int64
	snap, _ := config.NewSnapshot(map[string]any{config.KeyIngestFailedKeyThrottle: 3})
	dev := core.NewDevice(lookupCounter{f.st, &lookups}, core.StaticSettings{S: snap}, nil)
	const bad, good = "192.0.2.9", "192.0.2.10"
	wrong := "0000000000000000"
	at := t0
	ingest := func(src, key string) core.Outcome {
		res, err := dev.Ingest(ctx(t), core.IngestRequest{Channel: 70001, WriteKey: &key, Points: []core.InPoint{point(1, absent())}, Received: at, Source: src})
		if err != nil {
			t.Fatal(err)
		}
		return res.Outcome
	}
	// Three different failures: a wrong write key, a read without a valid
	// key, a wrong user key.
	if o := ingest(bad, wrong); o != core.Forbidden {
		t.Fatalf("wrong write key = %v", o)
	}
	if res, _ := dev.Read(ctx(t), core.ReadRequest{Channel: 70001, Creds: core.Credentials{ReadKey: param(wrong)}, Received: at, Source: bad}); res.Outcome != core.Forbidden {
		t.Fatalf("wrong read key = %v", res.Outcome)
	}
	if res, _ := dev.ListChannels(ctx(t), core.ListRequest{UserKey: param(wrong), Received: at, Source: bad}); res.Outcome != core.Forbidden {
		t.Fatalf("wrong user key = %v", res.Outcome)
	}
	before := lookups.Load()
	if o := ingest(bad, writeKey); o != core.Forbidden {
		t.Fatalf("valid key from a throttled address = %v", o)
	}
	if res, _ := dev.ListChannels(ctx(t), core.ListRequest{UserKey: param(ownerKey), Received: at, Source: bad}); res.Outcome != core.Forbidden {
		t.Fatalf("valid user key from a throttled address = %v", res.Outcome)
	}
	if n := lookups.Load() - before; n != 0 {
		t.Fatalf("throttled requests made %d store lookups", n)
	}
	if o := ingest(good, writeKey); o != core.OK {
		t.Fatalf("another address = %v", o)
	}
	if o := ingest("", wrong); o != core.Forbidden {
		t.Fatalf("unknown source = %v", o)
	}
	at = at.Add(20 * time.Second) // one token back at 3 per minute
	if o := ingest(bad, writeKey); o != core.OK {
		t.Fatalf("after the refill = %v", o)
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
