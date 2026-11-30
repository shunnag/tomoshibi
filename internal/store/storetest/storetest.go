// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package storetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// NativeStart is the native id start the opener must configure.
const NativeStart = 1_000_000

// Opener returns a fresh, empty, migrated store using NativeStart; it
// registers its own cleanup with t.
type Opener func(t *testing.T) store.Store

var now = time.Date(2026, 11, 30, 3, 0, 5, 120_000_000, time.UTC)

// Run runs the whole conformance suite.
func Run(t *testing.T, open Opener) {
	t.Run("Maintenance", func(t *testing.T) { testMaintenance(t, open) })
	t.Run("Settings", func(t *testing.T) { testSettings(t, open) })
	t.Run("Users", func(t *testing.T) { testUsers(t, open) })
	t.Run("ChannelIDs", func(t *testing.T) { testChannelIDs(t, open) })
	t.Run("DefaultBoard", func(t *testing.T) { testDefaultBoard(t, open) })
	t.Run("Quota", func(t *testing.T) { testChannelQuota(t, open) })
	for _, c := range pending {
		t.Run(c.name, func(t *testing.T) { t.Skip("M1 W4: not written yet: " + c.what) })
	}
}

// pending lists the cases still to be written (DESIGN 9.4, SPEC rules).
var pending = []struct{ name, what string }{
	{"PointsOrdering", "Query returns created DESC, seq DESC; duplicate and out-of-order created values keep insertion order as tie-break (R1, I15)"},
	{"Points1970", "1970-era and pre-1970 created values round-trip exactly; years 0001 and 9999 (C2, C11)"},
	{"PointsSparse", "absent fields stay absent; loc both-or-neither; cmnt and the tri-state hide round-trip (I10, I12, R6)"},
	{"PointsRangeEdges", "From/To are inclusive; Skip and Limit; AfterSeq; ExcludeHidden; RequireField (1.7, C-11)"},
	{"IngestDayCounter", "day counter resets when Day changes (instance-zone midnight), counts each stored point, survives DeleteAll (1.6, C-16)"},
	{"IngestDailyCap", "partial store up to DailyCap, Dropped and CapReached; a request at the cap stores nothing (1.6)"},
	{"IngestMinInterval", "TooFast inside MinIntervalMs of LastPost; a rejected request does not move the timer; empty requests do not start it (1.6, C-07)"},
	{"IngestState", "LastPost and LastPoint follow the last stored point; Received = Now; BadCreated accumulates (2.2)"},
	{"AnnotateEarliest", "Annotate updates the lowest seq at a duplicated created; no match returns false; empty cmnt removes (1.9)"},
	{"DeleteAll", "DeleteAll removes points, clears LastPoint, keeps LastPost and the day counter (1.10)"},
	{"Scan", "Scan streams created ASC, seq ASC and stops on the callback error (4.8)"},
	{"Retention", "Prune deletes by created, and by received for rows created before 2000-01-01 (2.5)"},
	{"IDsAllKinds", "boards, charts, users and notification targets allocate from NativeStart, skip imported ids, reject conflicts (C.17, C-34)"},
	{"DeviceKeys", "SetDeviceKeys keeps order, rejects a key used by another channel of the same user, allows the same key for another user (2.3)"},
	{"ChannelDelete", "Delete removes points, state, device keys and monitors; charts and boards remain (2.2)"},
	{"BoardsEnsureDefault", "EnsureDefault is idempotent and recreates a deleted default board (3.3, C.18)"},
	{"BoardsRepoint", "Repoint deletes an untouched auto board, keeps a touched one (2.11)"},
	{"BoardsQuota", "default boards are exempt from maxBd; maxCharts per board (5.1, C.18)"},
	{"BoardsLayout", "SetLayout updates tiles and chart height atomically"},
	{"ViewToken", "ByViewToken, ChartsChannel and ChannelOnPublicBoard (S-07, 1.7)"},
	{"GenerateDefaultCharts", "only once while FirstTime is set (4.5)"},
	{"SessionsTokens", "sessions CRUD and expiry; ConsumeToken is single use and honours expiry"},
	{"UsersDelete", "Delete cascades to everything the user owns"},
	{"Monitors", "one alive monitor per channel; data rules keep positions and shift on delete; latch updates (2.9)"},
	{"Outbox", "Due, MarkSent, MarkFailed (retry and final), Log order (13.3)"},
	{"Imports", "batch uniqueness per (channel, sha256), duplicate skipping, Rollback deletes exactly the batch rows (14.2)"},
	{"ConcurrentWriters", "concurrent Ingest calls on several channels lose nothing and keep seq unique"},
}

func ctx(t *testing.T) context.Context { return t.Context() }

func testMaintenance(t *testing.T, open Opener) {
	s := open(t)
	v, err := s.Maintenance().SchemaVersion(ctx(t))
	if err != nil {
		t.Fatal(err)
	}
	if v < 1 {
		t.Fatalf("schema version %d, want >= 1", v)
	}
	if err := s.Maintenance().Ping(ctx(t)); err != nil {
		t.Fatal(err)
	}
	if err := s.Maintenance().QuickCheck(ctx(t)); err != nil {
		t.Fatal(err)
	}
}

func testSettings(t *testing.T, open Opener) {
	s := open(t).Settings()
	if _, err := s.Get(ctx(t), "read.max_rows"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("Get on empty settings: %v, want ErrNotFound", err)
	}
	if err := s.Set(ctx(t), "read.max_rows", "2000", 0, now); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(ctx(t), "read.max_rows", "2500", 7, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx(t), "read.max_rows")
	if err != nil {
		t.Fatal(err)
	}
	if got.Value != "2500" || got.UpdatedBy != 7 || !got.UpdatedAt.Equal(now.Add(time.Second)) {
		t.Fatalf("got %+v", got)
	}
	all, err := s.All(ctx(t))
	if err != nil || len(all) != 1 {
		t.Fatalf("All = %v, %v", all, err)
	}
	if err := s.Delete(ctx(t), "read.max_rows"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx(t), "read.max_rows"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("after Delete: %v", err)
	}
}

func testUsers(t *testing.T, open Opener) {
	s := open(t)
	u, err := s.Users().Create(ctx(t), store.UserCreate{Email: "first@example.invalid", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if u.ID < NativeStart {
		t.Fatalf("native user id %d below native start", u.ID)
	}
	if u.Role != domain.RoleMember || u.State != domain.UserActive || u.Locale != "ja" || u.Prop == nil {
		t.Fatalf("defaults not applied: %+v", u)
	}
	imp, err := s.Users().Create(ctx(t), store.UserCreate{ID: 70001, Email: "legacy@example.invalid", UserKey: "0a1b2c3d4e5f607182", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if imp.ID != 70001 {
		t.Fatalf("imported user id %d", imp.ID)
	}
	byKey, err := s.Users().ByUserKey(ctx(t), "0a1b2c3d4e5f607182")
	if err != nil || byKey.ID != 70001 {
		t.Fatalf("ByUserKey = %+v, %v", byKey, err)
	}
	if _, err := s.Users().Create(ctx(t), store.UserCreate{Email: "FIRST@example.invalid", Now: now}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("e-mail differing only in case: %v, want ErrConflict", err)
	}
	if _, err := s.Users().Create(ctx(t), store.UserCreate{ID: 70001, Email: "x@example.invalid", Now: now}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("id in use: %v, want ErrConflict", err)
	}
	byMail, err := s.Users().ByEmail(ctx(t), "First@Example.invalid")
	if err != nil || byMail.ID != u.ID {
		t.Fatalf("ByEmail case-insensitive = %+v, %v", byMail, err)
	}
	if n, err := s.Users().Count(ctx(t)); err != nil || n != 2 {
		t.Fatalf("Count = %d, %v", n, err)
	}
	if _, err := s.Users().Get(ctx(t), 42); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("Get unknown: %v", err)
	}
}

func owner(t *testing.T, s store.Store) domain.User {
	t.Helper()
	u, err := s.Users().Create(ctx(t), store.UserCreate{Email: "owner@example.invalid", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func newChannel(id, user int64) store.ChannelCreate {
	return store.ChannelCreate{ID: id, UserID: user, WriteKey: "a1b2c3d4e5f60718", ReadKey: "f0e1d2c3b4a59687", Now: now,
		DefaultBoard: &store.BoardCreate{FirstTime: true, AutoUntouched: true, Now: now}}
}

// testChannelIDs covers the channel part of Appendix C item 17 (C-34).
func testChannelIDs(t *testing.T, open Opener) {
	s := open(t)
	u := owner(t, s)
	c1, _, err := s.Channels().Create(ctx(t), newChannel(0, u.ID))
	if err != nil {
		t.Fatal(err)
	}
	if c1.ID != NativeStart {
		t.Fatalf("first native channel id %d, want %d", c1.ID, NativeStart)
	}
	// Import below the native start after native objects exist.
	legacy, _, err := s.Channels().Create(ctx(t), newChannel(70001, u.ID))
	if err != nil || legacy.ID != 70001 {
		t.Fatalf("import 70001 = %d, %v", legacy.ID, err)
	}
	// An id in use is rejected, nothing renumbered.
	if _, _, err := s.Channels().Create(ctx(t), newChannel(70001, u.ID)); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("conflicting import: %v, want ErrConflict", err)
	}
	// An import at or above the start is skipped by the allocator.
	if _, _, err := s.Channels().Create(ctx(t), newChannel(NativeStart+1, u.ID)); err != nil {
		t.Fatal(err)
	}
	c3, _, err := s.Channels().Create(ctx(t), newChannel(0, u.ID))
	if err != nil {
		t.Fatal(err)
	}
	if c3.ID != NativeStart+2 {
		t.Fatalf("allocator returned %d, want %d (skipping the imported %d)", c3.ID, NativeStart+2, NativeStart+1)
	}
	list, err := s.Channels().ListByUser(ctx(t), u.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{70001, NativeStart, NativeStart + 1, NativeStart + 2}
	if len(list) != len(want) {
		t.Fatalf("ListByUser returned %d channels", len(list))
	}
	for i, ch := range list {
		if ch.ID != want[i] {
			t.Fatalf("ListByUser order: position %d is %d, want %d", i, ch.ID, want[i])
		}
	}
}

// testDefaultBoard: channel creation creates and links the default board in
// the same call; the channel reads back with defaults (SPEC 2.2, C-33).
func testDefaultBoard(t *testing.T, open Opener) {
	s := open(t)
	u := owner(t, s)
	ch, b, err := s.Channels().Create(ctx(t), newChannel(70001, u.ID))
	if err != nil {
		t.Fatal(err)
	}
	if b == nil || ch.DefaultBoard == 0 || ch.DefaultBoard != b.ID {
		t.Fatalf("default board not linked: channel bd=%d board=%+v", ch.DefaultBoard, b)
	}
	if b.ID < NativeStart || b.Channel != ch.ID || !b.FirstTime || !b.AutoUntouched || b.ChartHeight != 3 || b.Visibility != domain.VisibilityPrivate {
		t.Fatalf("default board fields: %+v", b)
	}
	got, err := s.Channels().Get(ctx(t), 70001)
	if err != nil {
		t.Fatal(err)
	}
	if got.Fields != domain.DefaultFields() || got.CreatedZone != domain.ZoneAuto || got.Public || got.DevKeys == nil {
		t.Fatalf("channel defaults: %+v", got)
	}
	st, err := s.Channels().State(ctx(t), 70001)
	if err != nil {
		t.Fatal(err)
	}
	if st.LastPost != 0 || st.LastPoint != nil || st.DayCount != 0 {
		t.Fatalf("fresh state: %+v", st)
	}
	if _, err := s.Channels().Get(ctx(t), 79999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown channel: %v", err)
	}
}

func testChannelQuota(t *testing.T, open Opener) {
	s := open(t)
	u := owner(t, s)
	c := newChannel(0, u.ID)
	c.MaxPerUser = 1
	if _, _, err := s.Channels().Create(ctx(t), c); err != nil {
		t.Fatal(err)
	}
	_, _, err := s.Channels().Create(ctx(t), c)
	var qe *store.QuotaError
	if !errors.Is(err, store.ErrQuota) || !errors.As(err, &qe) || qe.Limit != "maxCh" || qe.Max != 1 {
		t.Fatalf("second channel over quota: %v", err)
	}
}
