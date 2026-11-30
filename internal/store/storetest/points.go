// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package storetest

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// jst is the default instance zone; fixed so the suite needs no tzdata.
var jst = time.FixedZone("JST", 9*3600)

// all selects every row of a channel.
func all(ch int64) store.PointQuery {
	return store.PointQuery{Channel: ch, From: math.MinInt64, To: math.MaxInt64}
}

func pt(created int64, d1 float64) domain.Point {
	var p domain.Point
	p.Created = created
	p.SetValue(0, d1)
	return p
}

func dayOf(nowMs int64) string { return time.UnixMilli(nowMs).In(jst).Format("2006-01-02") }

func batchAt(ch, nowMs int64, pts ...domain.Point) store.IngestBatch {
	return store.IngestBatch{Channel: ch, Points: pts, Now: nowMs, Day: dayOf(nowMs)}
}

// channelFor creates a user and one channel with the given id.
func channelFor(t *testing.T, s store.Store, id int64) domain.Channel {
	t.Helper()
	u := owner(t, s)
	c, _, err := s.Channels().Create(ctx(t), newChannel(id, u.ID))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func ingest(t *testing.T, s store.Store, b store.IngestBatch) store.IngestOutcome {
	t.Helper()
	out, err := s.Points().Ingest(ctx(t), b)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func query(t *testing.T, s store.Store, q store.PointQuery) []domain.Point {
	t.Helper()
	rows, err := s.Points().Query(ctx(t), q)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// d1s returns the d1 values of rows in order.
func d1s(rows []domain.Point) []float64 {
	out := make([]float64, len(rows))
	for i := range rows {
		out[i], _ = rows[i].Value(0)
	}
	return out
}

func wantD1(t *testing.T, rows []domain.Point, want ...float64) {
	t.Helper()
	got := d1s(rows)
	if len(got) != len(want) {
		t.Fatalf("rows d1 = %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("rows d1 = %v, want %v", got, want)
		}
	}
}

var nowMs = now.UnixMilli()

func testPointsOrdering(t *testing.T, open Opener) {
	s := open(t)
	ch := channelFor(t, s, 70001).ID
	ingest(t, s, batchAt(ch, nowMs, pt(2000, 1), pt(1000, 2), pt(2000, 3)))
	ingest(t, s, batchAt(ch, nowMs+1, pt(1000, 4), pt(3000, 5)))
	rows := query(t, s, all(ch))
	wantD1(t, rows, 5, 3, 1, 4, 2)
	seen := map[int64]bool{}
	for i, r := range rows {
		if r.Channel != ch || seen[r.Seq] {
			t.Fatalf("row %d: channel %d seq %d (duplicate seq or wrong channel)", i, r.Channel, r.Seq)
		}
		seen[r.Seq] = true
		if i > 0 && rows[i-1].Created == r.Created && rows[i-1].Seq <= r.Seq {
			t.Fatalf("tie at created %d not ordered by seq DESC: %d then %d", r.Created, rows[i-1].Seq, r.Seq)
		}
	}
	// Insertion order is the seq order: d1 = 1, 2, 3, 4, 5.
	bySeq := map[float64]int64{}
	for _, r := range rows {
		v, _ := r.Value(0)
		bySeq[v] = r.Seq
	}
	for v := 1.0; v < 5; v++ {
		if bySeq[v] >= bySeq[v+1] {
			t.Fatalf("seq of d1=%v (%d) not below seq of d1=%v (%d)", v, bySeq[v], v+1, bySeq[v+1])
		}
	}
}

func testPoints1970(t *testing.T, open Opener) {
	s := open(t)
	ch := channelFor(t, s, 70001).ID
	year1 := time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	year9999 := time.Date(9999, 12, 31, 23, 59, 59, 999_000_000, time.UTC).UnixMilli()
	created := []int64{0, 5, 10, -1000, year1, year9999, 1764471600000}
	var pts []domain.Point
	for i, c := range created {
		pts = append(pts, pt(c, float64(i)))
	}
	ingest(t, s, batchAt(ch, nowMs, pts...))
	rows := query(t, s, all(ch))
	wantD1(t, rows, 5, 6, 2, 1, 0, 3, 4)
	for _, r := range rows {
		v, _ := r.Value(0)
		if r.Created != created[int(v)] {
			t.Fatalf("created %d did not round-trip (got %d)", created[int(v)], r.Created)
		}
	}
	// A window inside January 1970.
	wantD1(t, query(t, s, store.PointQuery{Channel: ch, From: 0, To: 9}), 1, 0)
}

func testPointsSparse(t *testing.T, open Opener) {
	s := open(t)
	ch := channelFor(t, s, 70001).ID
	var a domain.Point
	a.Created = 100
	a.SetValue(1, 1e-7)
	a.SetValue(6, -math.MaxFloat64)
	a.HasLoc, a.Lat, a.Lng = true, 35.6, 139.7
	a.Cmnt = "ドア開"
	var b domain.Point
	b.Created = 200 // nothing but created (I14)
	ingest(t, s, batchAt(ch, nowMs, a, b))
	rows := query(t, s, all(ch))
	if len(rows) != 2 {
		t.Fatalf("%d rows", len(rows))
	}
	got := rows[1]
	if got.Has != a.Has || got.D[1] != 1e-7 || got.D[6] != -math.MaxFloat64 || !got.HasLoc || got.Lat != 35.6 || got.Lng != 139.7 ||
		got.Cmnt != "ドア開" || got.Hide != domain.HideUnset {
		t.Fatalf("sparse point round trip: %+v", got)
	}
	if e := rows[0]; e.Has != 0 || e.HasLoc || e.Cmnt != "" || e.Hide != domain.HideUnset {
		t.Fatalf("empty point round trip: %+v", e)
	}
	tr, fa := true, false
	if ok, err := s.Points().AnnotateRow(ctx(t), ch, rows[0].Created, rows[0].Seq, store.Annotation{Hide: &tr}); err != nil || !ok {
		t.Fatalf("AnnotateRow = %v, %v", ok, err)
	}
	if ok, err := s.Points().AnnotateRow(ctx(t), ch, rows[1].Created, rows[1].Seq, store.Annotation{Hide: &fa}); err != nil || !ok {
		t.Fatalf("AnnotateRow = %v, %v", ok, err)
	}
	if ok, err := s.Points().AnnotateRow(ctx(t), ch, rows[1].Created, rows[1].Seq+1000, store.Annotation{Hide: &fa}); err != nil || ok {
		t.Fatalf("AnnotateRow of a missing row = %v, %v", ok, err)
	}
	rows = query(t, s, all(ch))
	if rows[0].Hide != domain.HideTrue || rows[1].Hide != domain.HideFalse {
		t.Fatalf("hide tri-state: %v, %v", rows[0].Hide, rows[1].Hide)
	}
}

func testPointsRangeEdges(t *testing.T, open Opener) {
	s := open(t)
	ch := channelFor(t, s, 70001).ID
	var pts []domain.Point
	for i := 1; i <= 5; i++ {
		p := pt(int64(i*10), float64(i))
		if i%2 == 0 {
			p.SetValue(1, float64(i)) // d2 on 20 and 40
		}
		pts = append(pts, p)
	}
	ingest(t, s, batchAt(ch, nowMs, pts...))
	q := store.PointQuery{Channel: ch, From: 20, To: 40}
	wantD1(t, query(t, s, q), 4, 3, 2)
	q.Skip, q.Limit = 1, 1
	wantD1(t, query(t, s, q), 3)
	q.Skip, q.Limit = 2, 0
	wantD1(t, query(t, s, q), 2)
	wantD1(t, query(t, s, store.PointQuery{Channel: ch, From: 21, To: 39}), 3)
	wantD1(t, query(t, s, store.PointQuery{Channel: ch, From: 40, To: 20}))
	rows := query(t, s, all(ch))
	third := rows[2] // d1 = 3
	q = all(ch)
	q.AfterSeq = third.Seq
	wantD1(t, query(t, s, q), 5, 4)
	q = all(ch)
	q.RequireField = 2
	wantD1(t, query(t, s, q), 4, 2)
	tr := true
	if ok, err := s.Points().Annotate(ctx(t), ch, 40, store.Annotation{Hide: &tr}); err != nil || !ok {
		t.Fatalf("Annotate = %v, %v", ok, err)
	}
	q = all(ch)
	q.ExcludeHidden = true
	wantD1(t, query(t, s, q), 5, 3, 2, 1)
	q.Limit = 2
	wantD1(t, query(t, s, q), 5, 3)
	// Another channel's rows never leak in.
	other := channelFor2(t, s, 70002)
	ingest(t, s, batchAt(other, nowMs, pt(30, 99)))
	wantD1(t, query(t, s, store.PointQuery{Channel: ch, From: 30, To: 30}), 3)
}

// channelFor2 creates a second channel for the existing owner.
func channelFor2(t *testing.T, s store.Store, id int64) int64 {
	t.Helper()
	u, err := s.Users().ByEmail(ctx(t), "owner@example.invalid")
	if err != nil {
		t.Fatal(err)
	}
	c := newChannel(id, u.ID)
	c.WriteKey, c.ReadKey = "b2c3d4e5f6071829", "e1d2c3b4a5968778"
	ch, _, err := s.Channels().Create(ctx(t), c)
	if err != nil {
		t.Fatal(err)
	}
	return ch.ID
}

func testIngestDayCounter(t *testing.T, open Opener) {
	s := open(t)
	ch := channelFor(t, s, 70001).ID
	beforeMidnight := time.Date(2026, 11, 30, 14, 59, 59, 999_000_000, time.UTC).UnixMilli() // 23:59:59.999 JST
	atMidnight := beforeMidnight + 1                                                         // 00:00 JST next day
	if out := ingest(t, s, batchAt(ch, beforeMidnight-1000, pt(1, 1), pt(2, 2))); out.DayCount != 2 || out.Stored != 2 {
		t.Fatalf("first request: %+v", out)
	}
	if out := ingest(t, s, batchAt(ch, beforeMidnight, pt(3, 3))); out.DayCount != 3 {
		t.Fatalf("same day: %+v", out)
	}
	st, err := s.Channels().State(ctx(t), ch)
	if err != nil || st.Day != "2026-11-30" || st.DayCount != 3 {
		t.Fatalf("state before midnight: %+v, %v", st, err)
	}
	// The counter follows the day of the call, not created (C-16).
	if out := ingest(t, s, batchAt(ch, atMidnight, pt(-5, 4))); out.DayCount != 1 {
		t.Fatalf("after instance-zone midnight: %+v", out)
	}
	if _, err := s.Points().DeleteAll(ctx(t), ch); err != nil {
		t.Fatal(err)
	}
	st, err = s.Channels().State(ctx(t), ch)
	if err != nil || st.Day != "2026-12-01" || st.DayCount != 1 {
		t.Fatalf("after DeleteAll: %+v, %v", st, err)
	}
	if out := ingest(t, s, batchAt(ch, atMidnight+10, pt(6, 6))); out.DayCount != 2 {
		t.Fatalf("DeleteAll must not decrement the counter: %+v", out)
	}
}

func testIngestDailyCap(t *testing.T, open Opener) {
	s := open(t)
	ch := channelFor(t, s, 70001).ID
	capped := func(nowMs int64, pts ...domain.Point) store.IngestOutcome {
		b := batchAt(ch, nowMs, pts...)
		b.DailyCap = 3
		return ingest(t, s, b)
	}
	if out := capped(nowMs, pt(1, 1), pt(2, 2)); out.Stored != 2 || out.Dropped != 0 || out.CapReached {
		t.Fatalf("under the cap: %+v", out)
	}
	if out := capped(nowMs+1, pt(3, 3), pt(4, 4)); out.Stored != 1 || out.Dropped != 1 || !out.CapReached || out.DayCount != 3 {
		t.Fatalf("partial store: %+v", out)
	}
	if out := capped(nowMs+2, pt(5, 5)); out.Stored != 0 || out.Dropped != 1 || !out.CapReached {
		t.Fatalf("at the cap: %+v", out)
	}
	wantD1(t, query(t, s, all(ch)), 3, 2, 1)
	st, _ := s.Channels().State(ctx(t), ch)
	if st.LastPost != nowMs+1 {
		t.Fatalf("a request that stored nothing moved LastPost to %d", st.LastPost)
	}
	nextDay := nowMs + 24*3600*1000
	if out := capped(nextDay, pt(6, 6)); out.Stored != 1 || out.DayCount != 1 {
		t.Fatalf("next day: %+v", out)
	}
}

func testIngestMinInterval(t *testing.T, open Opener) {
	s := open(t)
	ch := channelFor(t, s, 70001).ID
	limited := func(nowMs int64, pts ...domain.Point) store.IngestOutcome {
		b := batchAt(ch, nowMs, pts...)
		b.MinIntervalMs = 5000
		return ingest(t, s, b)
	}
	// An empty request stores nothing and does not start the timer.
	if out := limited(nowMs - 10); out.Stored != 0 || out.TooFast {
		t.Fatalf("empty request: %+v", out)
	}
	if out := limited(nowMs, pt(1, 1)); out.Stored != 1 || out.TooFast {
		t.Fatalf("first: %+v", out)
	}
	if out := limited(nowMs+100, pt(2, 2)); out.Stored != 0 || !out.TooFast {
		t.Fatalf("too fast: %+v", out)
	}
	if out := limited(nowMs+4999, pt(3, 3)); !out.TooFast {
		t.Fatalf("4999 ms: %+v", out)
	}
	// The rejected requests did not restart the timer.
	if out := limited(nowMs+5000, pt(4, 4)); out.Stored != 1 || out.TooFast {
		t.Fatalf("5000 ms after the accepted one: %+v", out)
	}
	wantD1(t, query(t, s, all(ch)), 4, 1)
	st, _ := s.Channels().State(ctx(t), ch)
	if st.LastPost != nowMs+5000 || st.DayCount != 2 {
		t.Fatalf("state: %+v", st)
	}
	// Without the limit nothing is too fast.
	if out := ingest(t, s, batchAt(ch, nowMs+5001, pt(5, 5))); out.TooFast || out.Stored != 1 {
		t.Fatalf("limit off: %+v", out)
	}
}

func testIngestState(t *testing.T, open Opener) {
	s := open(t)
	ch := channelFor(t, s, 70001).ID
	b := batchAt(ch, nowMs, pt(500, 1), pt(100, 2))
	b.BadCreated = 1
	ingest(t, s, b)
	st, err := s.Channels().State(ctx(t), ch)
	if err != nil {
		t.Fatal(err)
	}
	if st.LastPost != nowMs || st.LastPoint == nil || st.BadCreated != 1 {
		t.Fatalf("state: %+v", st)
	}
	// LastPoint is the newest-arrived point (the last of the request), not
	// the one with the largest created.
	lp := st.LastPoint
	if v, _ := lp.Value(0); v != 2 || lp.Created != 100 || lp.Received != nowMs || lp.Channel != ch || lp.Seq == 0 {
		t.Fatalf("LastPoint: %+v", lp)
	}
	for _, r := range query(t, s, all(ch)) {
		if r.Received != nowMs {
			t.Fatalf("Received = %d, want %d", r.Received, nowMs)
		}
	}
	b = batchAt(ch, nowMs+1000, pt(50, 3))
	b.BadCreated = 2
	ingest(t, s, b)
	st, _ = s.Channels().State(ctx(t), ch)
	if v, _ := st.LastPoint.Value(0); v != 3 || st.LastPost != nowMs+1000 || st.BadCreated != 3 {
		t.Fatalf("second state: %+v", st)
	}
	if _, err := s.Points().Ingest(ctx(t), batchAt(79999, nowMs, pt(1, 1))); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("ingest into an unknown channel: %v", err)
	}
	if err := s.Channels().CountRejected(ctx(t), ch, "bad_key"); err != nil {
		t.Fatal(err)
	}
	if err := s.Channels().CountRejected(ctx(t), ch, "bad_key"); err != nil {
		t.Fatal(err)
	}
	if err := s.Channels().CountRejected(ctx(t), ch, "too_fast"); err != nil {
		t.Fatal(err)
	}
	st, _ = s.Channels().State(ctx(t), ch)
	if st.Rejected["bad_key"] != 2 || st.Rejected["too_fast"] != 1 {
		t.Fatalf("rejected counters: %v", st.Rejected)
	}
	// Batches add to the counters; unknown channels are skipped.
	if err := s.Channels().AddRejected(ctx(t), map[int64]map[string]int64{
		ch:    {"bad_key": 998, "bad_json": 3, "too_large": 0},
		79999: {"bad_key": 1},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Channels().AddRejected(ctx(t), nil); err != nil {
		t.Fatal(err)
	}
	st, _ = s.Channels().State(ctx(t), ch)
	if st.Rejected["bad_key"] != 1000 || st.Rejected["too_fast"] != 1 || st.Rejected["bad_json"] != 3 || len(st.Rejected) != 3 {
		t.Fatalf("rejected counters after AddRejected: %v", st.Rejected)
	}
}

func testAnnotateEarliest(t *testing.T, open Opener) {
	s := open(t)
	ch := channelFor(t, s, 70001).ID
	ingest(t, s, batchAt(ch, nowMs, pt(1000, 1)))
	ingest(t, s, batchAt(ch, nowMs+1, pt(1000, 2)))
	x := "x"
	if ok, err := s.Points().Annotate(ctx(t), ch, 1000, store.Annotation{Cmnt: &x}); err != nil || !ok {
		t.Fatalf("Annotate = %v, %v", ok, err)
	}
	rows := query(t, s, all(ch))
	if rows[0].Cmnt != "" || rows[1].Cmnt != "x" {
		t.Fatalf("comment not on the earliest-inserted row: %q, %q", rows[0].Cmnt, rows[1].Cmnt)
	}
	if ok, err := s.Points().Annotate(ctx(t), ch, 1001, store.Annotation{Cmnt: &x}); err != nil || ok {
		t.Fatalf("no match = %v, %v", ok, err)
	}
	empty, tr := "", true
	if ok, err := s.Points().Annotate(ctx(t), ch, 1000, store.Annotation{Cmnt: &empty, Hide: &tr}); err != nil || !ok {
		t.Fatalf("Annotate = %v, %v", ok, err)
	}
	rows = query(t, s, all(ch))
	if rows[1].Cmnt != "" || rows[1].Hide != domain.HideTrue || rows[0].Hide != domain.HideUnset {
		t.Fatalf("after removing the comment: %+v", rows)
	}
}

func testDeleteAll(t *testing.T, open Opener) {
	s := open(t)
	ch := channelFor(t, s, 70001).ID
	other := channelFor2(t, s, 70002)
	ingest(t, s, batchAt(ch, nowMs, pt(1, 1), pt(2, 2)))
	ingest(t, s, batchAt(other, nowMs, pt(1, 9)))
	n, err := s.Points().DeleteAll(ctx(t), ch)
	if err != nil || n != 2 {
		t.Fatalf("DeleteAll = %d, %v", n, err)
	}
	if rows := query(t, s, all(ch)); len(rows) != 0 {
		t.Fatalf("%d rows left", len(rows))
	}
	if rows := query(t, s, all(other)); len(rows) != 1 {
		t.Fatalf("other channel lost rows: %d", len(rows))
	}
	st, _ := s.Channels().State(ctx(t), ch)
	if st.LastPoint != nil || st.LastPost != nowMs || st.DayCount != 2 {
		t.Fatalf("state after DeleteAll: %+v", st)
	}
	if n, err := s.Points().DeleteAll(ctx(t), ch); err != nil || n != 0 {
		t.Fatalf("DeleteAll on an empty channel = %d, %v", n, err)
	}
	if c, err := s.Points().Count(ctx(t), other); err != nil || c != 1 {
		t.Fatalf("Count = %d, %v", c, err)
	}
}

func testScan(t *testing.T, open Opener) {
	s := open(t)
	ch := channelFor(t, s, 70001).ID
	ingest(t, s, batchAt(ch, nowMs, pt(20, 1), pt(10, 2), pt(20, 3), pt(30, 4)))
	tr := true
	if _, err := s.Points().Annotate(ctx(t), ch, 30, store.Annotation{Hide: &tr}); err != nil {
		t.Fatal(err)
	}
	var got []float64
	err := s.Points().Scan(ctx(t), store.ScanQuery{Channel: ch, From: math.MinInt64, To: math.MaxInt64}, func(p domain.Point) error {
		v, _ := p.Value(0)
		got = append(got, v)
		return nil
	})
	if err != nil || len(got) != 4 || got[0] != 2 || got[1] != 1 || got[2] != 3 || got[3] != 4 {
		t.Fatalf("Scan order = %v, %v", got, err)
	}
	got = nil
	err = s.Points().Scan(ctx(t), store.ScanQuery{Channel: ch, From: 15, To: 40, ExcludeHidden: true}, func(p domain.Point) error {
		v, _ := p.Value(0)
		got = append(got, v)
		return nil
	})
	if err != nil || len(got) != 2 || got[0] != 1 || got[1] != 3 {
		t.Fatalf("Scan range without hidden = %v, %v", got, err)
	}
	stop := errors.New("stop")
	calls := 0
	err = s.Points().Scan(ctx(t), store.ScanQuery{Channel: ch, From: math.MinInt64, To: math.MaxInt64}, func(domain.Point) error {
		calls++
		return stop
	})
	if !errors.Is(err, stop) || calls != 1 {
		t.Fatalf("Scan did not stop on the callback error: %v after %d calls", err, calls)
	}
}

// testEach: Each streams exactly the rows of Query, in the same order, and
// stops on the callback's error and on the end of its context.
func testEach(t *testing.T, open Opener) {
	s := open(t)
	ch := channelFor(t, s, 70001).ID
	ingest(t, s, batchAt(ch, nowMs, pt(20, 1), pt(10, 2), pt(20, 3), pt(30, 4)))
	for _, q := range []store.PointQuery{all(ch), {Channel: ch, From: 15, To: 40, Limit: 2}, {Channel: ch, From: math.MinInt64, To: math.MaxInt64, Skip: 1}} {
		want := query(t, s, q)
		var got []domain.Point
		if err := s.Points().Each(ctx(t), q, func(p domain.Point) error { got = append(got, p); return nil }); err != nil {
			t.Fatal(err)
		}
		if len(got) != len(want) {
			t.Fatalf("Each %+v: %d rows, Query %d", q, len(got), len(want))
		}
		for i := range got {
			if got[i].Seq != want[i].Seq || got[i].Created != want[i].Created {
				t.Fatalf("Each %+v row %d = %+v, Query %+v", q, i, got[i], want[i])
			}
		}
	}
	stop := errors.New("stop")
	calls := 0
	if err := s.Points().Each(ctx(t), all(ch), func(domain.Point) error { calls++; return stop }); !errors.Is(err, stop) || calls != 1 {
		t.Fatalf("Each did not stop on the callback error: %v after %d calls", err, calls)
	}
	c, cancel := context.WithCancel(ctx(t))
	cancel()
	calls = 0
	if err := s.Points().Each(c, all(ch), func(domain.Point) error { calls++; return nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("Each with an ended context = %v after %d calls", err, calls)
	}
}

func testRetention(t *testing.T, open Opener) {
	s := open(t)
	ch := channelFor(t, s, 70001).ID
	other := channelFor2(t, s, 70002)
	e2000 := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	cutoff := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	oldArrival := cutoff - 1000
	newArrival := cutoff + 1000
	ingest(t, s, batchAt(ch, oldArrival,
		pt(5, 1),           // 1970 waveform, arrived before the cutoff: pruned by arrival
		pt(cutoff-1, 2),    // created just before the cutoff: pruned
		pt(e2000-1, 3),     // 1999, arrived before the cutoff: pruned by arrival
		pt(cutoff+500, 4))) // created after the cutoff: kept
	ingest(t, s, batchAt(ch, newArrival,
		pt(7, 5),       // 1970 waveform, recent arrival: kept
		pt(e2000, 6),   // created 2000-01-01: pruned by created
		pt(cutoff, 7))) // created at the cutoff: kept (not before it)
	ingest(t, s, batchAt(other, oldArrival, pt(5, 8), pt(e2000, 9)))
	n, err := s.Points().Prune(ctx(t), store.PruneRequest{Channel: ch, Cutoff: cutoff, Epoch2000: e2000, BatchSize: 1})
	if err != nil || n != 4 {
		t.Fatalf("Prune = %d, %v; want 4", n, err)
	}
	wantD1(t, query(t, s, all(ch)), 4, 7, 5)
	wantD1(t, query(t, s, all(other)), 9, 8)
	if n, err := s.Points().Prune(ctx(t), store.PruneRequest{Channel: ch, Cutoff: cutoff, Epoch2000: e2000}); err != nil || n != 0 {
		t.Fatalf("second Prune = %d, %v", n, err)
	}
}

func testConcurrentWriters(t *testing.T, open Opener) {
	s := open(t)
	u := owner(t, s)
	chs := make([]int64, 4)
	for i := range chs {
		c := newChannel(int64(70001+i), u.ID)
		ch, _, err := s.Channels().Create(ctx(t), c)
		if err != nil {
			t.Fatal(err)
		}
		chs[i] = ch.ID
	}
	const writers, requests = 8, 40
	errs := make(chan error, writers)
	for w := 0; w < writers; w++ {
		go func() {
			for r := 0; r < requests; r++ {
				ch := chs[(w+r)%len(chs)]
				pts := make([]domain.Point, 1+r%3)
				for i := range pts {
					pts[i] = pt(int64(r), float64(w*1000+r))
				}
				if _, err := s.Points().Ingest(ctx(t), batchAt(ch, nowMs, pts...)); err != nil {
					errs <- err
					return
				}
			}
			errs <- nil
		}()
	}
	for w := 0; w < writers; w++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	want := map[int64]int64{}
	for w := 0; w < writers; w++ {
		for r := 0; r < requests; r++ {
			want[chs[(w+r)%len(chs)]] += int64(1 + r%3)
		}
	}
	seqs := map[int64]bool{}
	for _, ch := range chs {
		rows := query(t, s, all(ch))
		if int64(len(rows)) != want[ch] {
			t.Fatalf("channel %d holds %d rows, want %d", ch, len(rows), want[ch])
		}
		for _, r := range rows {
			if seqs[r.Seq] {
				t.Fatalf("seq %d used twice", r.Seq)
			}
			seqs[r.Seq] = true
		}
		st, _ := s.Channels().State(ctx(t), ch)
		if st.DayCount != want[ch] {
			t.Fatalf("channel %d day counter %d, want %d", ch, st.DayCount, want[ch])
		}
	}
}
