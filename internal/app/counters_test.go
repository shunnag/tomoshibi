// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/store"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

// Synthetic fixtures (CLEANROOM.md).
const (
	testUserKey  = "0a1b2c3d4e5f607182"
	testWriteKey = "a1b2c3d4e5f60718"
	testReadKey  = "f0e1d2c3b4a59687"
	wrongKey     = "0000000000000000"
)

var testNow = time.Date(2026, 11, 30, 3, 0, 5, 120_000_000, time.UTC)

// newCounterApp opens an App on a fresh data directory with channel 70001
// (minimum interval 60 s) and 70002 (daily cap 1), one accepted post each,
// and ingest.max_body_bytes at its minimum of 1024.
func newCounterApp(t *testing.T, dir string, flush time.Duration) *App {
	t.Helper()
	a, err := New(t.Context(), Options{DataDir: dir, Clock: core.NewFakeClock(testNow), CounterFlushInterval: flush})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := a.Store.Settings().Set(ctx, config.KeyIngestMaxBodyBytes, "1024", 0, testNow); err != nil {
		t.Fatal(err)
	}
	// The counter tests send hundreds of wrong keys from one address: the
	// failed-key throttle (TestFailedKeyThrottle) would cut them short.
	if err := a.Store.Settings().Set(ctx, config.KeyIngestFailedKeyThrottle, "0", 0, testNow); err != nil {
		t.Fatal(err)
	}
	if err := a.ReloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
	u, err := a.Store.Users().Create(ctx, store.UserCreate{ID: 70001, Email: "owner70001@example.invalid", UserKey: testUserKey, Now: testNow})
	if err != nil {
		t.Fatal(err)
	}
	minInt, capN := int64(60_000), int64(1)
	for _, c := range []struct {
		id    int64
		patch store.ChannelPatch
	}{
		{70001, store.ChannelPatch{MinIntervalMs: &minInt, Now: testNow}},
		{70002, store.ChannelPatch{DailyCap: &capN, Now: testNow}},
	} {
		if _, _, err := a.Store.Channels().Create(ctx, store.ChannelCreate{ID: c.id, UserID: u.ID, WriteKey: testWriteKey, ReadKey: testReadKey, Now: testNow}); err != nil {
			t.Fatal(err)
		}
		if _, err := a.Store.Channels().Update(ctx, c.id, c.patch); err != nil {
			t.Fatal(err)
		}
	}
	return a
}

func post(t *testing.T, h http.Handler, ch, body string) int {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v2/channels/"+ch+"/data", strings.NewReader(body)))
	return rec.Code
}

// TestRejectedRequestsWriteNothing: 1000 rejected requests (all five
// reasons) queue no store write; their counts reach the store in one write
// at the flush (SPEC A5).
func TestRejectedRequestsWriteNothing(t *testing.T) {
	a := newCounterApp(t, t.TempDir(), time.Hour)
	t.Cleanup(func() { _ = a.Close() })
	h := a.Handler()
	valid := `{"writeKey":"` + testWriteKey + `","d1":1}`
	for _, ch := range []string{"70001", "70002"} {
		if code := post(t, h, ch, valid); code != 200 {
			t.Fatalf("first post to %s = %d", ch, code)
		}
	}
	before := a.Store.WriteOps()
	const rounds = 200
	for i := 0; i < rounds; i++ {
		for _, c := range []struct {
			ch, body string
			want     int
		}{
			{"70001", `{"writeKey":"` + wrongKey + `","d1":1}`, 403}, // bad_key
			{"70001", valid, 403},                     // too_fast
			{"70002", valid, 429},                     // daily_cap
			{"70002", "{oops", 400},                   // bad_json
			{"70002", strings.Repeat("x", 2048), 413}, // too_large
		} {
			if code := post(t, h, c.ch, c.body); code != c.want {
				t.Fatalf("round %d: %s %.20q = %d, want %d", i, c.ch, c.body, code, c.want)
			}
		}
	}
	if got := a.Store.WriteOps() - before; got != 0 {
		t.Fatalf("%d rejected requests queued %d store writes, want 0", 5*rounds, got)
	}
	if err := a.FlushCounters(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := a.Store.WriteOps() - before; got != 1 {
		t.Fatalf("the flush queued %d store writes, want 1", got)
	}
	st1, _ := a.Store.Channels().State(t.Context(), 70001)
	st2, _ := a.Store.Channels().State(t.Context(), 70002)
	if st1.Rejected["bad_key"] != rounds || st1.Rejected["too_fast"] != rounds ||
		st2.Rejected["daily_cap"] != rounds || st2.Rejected["bad_json"] != rounds || st2.Rejected["too_large"] != rounds {
		t.Fatalf("counters = %v, %v", st1.Rejected, st2.Rejected)
	}
}

// TestCounterFlushPeriodicAndOnClose: the counters reach the store on the
// timer and at Close.
func TestCounterFlushPeriodicAndOnClose(t *testing.T) {
	dir := t.TempDir()
	a := newCounterApp(t, dir, 20*time.Millisecond)
	h := a.Handler()
	bad := `{"writeKey":"` + wrongKey + `","d1":1}`
	if code := post(t, h, "70001", bad); code != 403 {
		t.Fatalf("wrong key = %d", code)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		st, _ := a.Store.Channels().State(t.Context(), 70001)
		if st.Rejected["bad_key"] == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("periodic flush did not happen: %v", st.Rejected)
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Stop the timer first so that only Close can write the next count.
	a.stopFlushLoop()
	if code := post(t, h, "70001", bad); code != 403 {
		t.Fatalf("wrong key = %d", code)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := sqlite.Open(context.Background(), sqlite.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if st, _ := db.Channels().State(t.Context(), 70001); st.Rejected["bad_key"] != 2 {
		t.Fatalf("after Close: %v", st.Rejected)
	}
}

// TestShutdownFlushesCounters: Shutdown writes the pending counts.
func TestShutdownFlushesCounters(t *testing.T) {
	a := newCounterApp(t, t.TempDir(), time.Hour)
	t.Cleanup(func() { _ = a.Close() })
	if code := post(t, a.Handler(), "70002", "{oops"); code != 400 {
		t.Fatalf("bad JSON = %d", code)
	}
	if err := a.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	if st, _ := a.Store.Channels().State(t.Context(), 70002); st.Rejected["bad_json"] != 1 {
		t.Fatalf("after Shutdown: %v", st.Rejected)
	}
}
