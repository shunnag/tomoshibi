// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// TestSeriesAggregation: buckets in the viewer zone, hidden rows left out,
// the average over the rows that carry the field, oldest first.
func TestSeriesAggregation(t *testing.T) {
	n := newNative(t, nil)
	ctx := t.Context()
	c := n.create(n.owner).Channel
	// 10:05, 10:20, 10:40, 11:10 in Asia/Kolkata (UTC+5:30): with 60-minute
	// buckets the local hours 10 and 11 hold three and one rows.
	base := time.Date(2026, 11, 30, 4, 35, 0, 0, time.UTC)
	n.ingest(c.ID,
		pt(base, map[int]float64{1: 1, 2: 10}),
		pt(base.Add(15*time.Minute), map[int]float64{1: 3}),
		pt(base.Add(35*time.Minute), map[int]float64{1: 100, 2: 1000}),
		pt(base.Add(65*time.Minute), map[int]float64{2: 7}),
	)
	all, err := n.pts.Series(ctx, n.owner, core.SeriesQuery{Channel: c.ID, N: 10})
	if err != nil {
		t.Fatal(err)
	}
	hidden := all.Rows[1] // the 10:40 row
	hide := true
	if _, err := n.pts.Annotate(ctx, n.owner, c.ID, hidden.Created, hidden.Seq, nil, &hide); err != nil {
		t.Fatal(err)
	}
	s, err := n.pts.Series(ctx, n.owner, core.SeriesQuery{Channel: c.ID, N: 10, BucketMin: 60, Agg: "average", TZ: "Asia/Kolkata"})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Rows) != 0 || len(s.Buckets) != 2 || s.LastSeq != all.Rows[0].Seq {
		t.Fatalf("series %+v", s)
	}
	b0, b1 := s.Buckets[0], s.Buckets[1]
	if !b0.Start.Equal(time.Date(2026, 11, 30, 4, 30, 0, 0, time.UTC)) || !b1.Start.Equal(time.Date(2026, 11, 30, 5, 30, 0, 0, time.UTC)) {
		t.Fatalf("bucket starts %v %v", b0.Start, b1.Start)
	}
	if b0.Values[0] == nil || *b0.Values[0] != 2 || b0.Values[1] == nil || *b0.Values[1] != 10 || b1.Values[0] != nil || *b1.Values[1] != 7 {
		t.Fatalf("bucket values %v %v", b0.Values, b1.Values)
	}
	s, err = n.pts.Series(ctx, n.owner, core.SeriesQuery{Channel: c.ID, BucketMin: 15, Agg: "sum", TZ: "UTC", Fields: []int{1}})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Buckets) != 2 || *s.Buckets[0].Values[0] != 1 || *s.Buckets[1].Values[0] != 3 || s.Buckets[0].Values[1] != nil {
		t.Fatalf("15-minute sums of d1 %+v", s.Buckets)
	}
	for _, bad := range []core.SeriesQuery{
		{BucketMin: 7, Agg: "sum"}, {BucketMin: 10, Agg: "max"}, {BucketMin: 10, Agg: "sum", AfterSeq: 1},
	} {
		bad.Channel = c.ID
		var inv *domain.InvalidError
		if _, err := n.pts.Series(ctx, n.owner, bad); !errors.As(err, &inv) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}

// TestAnnotateRow: the owner and administrators edit the comment and hide
// flag of one row; other accounts and unknown rows are not found.
func TestAnnotateRow(t *testing.T) {
	n := newNative(t, nil)
	ctx := t.Context()
	c := n.create(n.owner).Channel
	at := time.Date(2026, 11, 30, 1, 0, 0, 0, time.UTC)
	n.ingest(c.ID, pt(at, map[int]float64{1: 1}), pt(at, map[int]float64{1: 2}))
	all, err := n.pts.Series(ctx, n.owner, core.SeriesQuery{Channel: c.ID})
	if err != nil {
		t.Fatal(err)
	}
	second := all.Rows[0] // same created time, the later seq
	cmnt := "calibrated"
	p, err := n.pts.Annotate(ctx, n.owner, c.ID, second.Created, second.Seq, &cmnt, nil)
	if err != nil || p.Cmnt != cmnt || p.Seq != second.Seq || p.Hide != domain.HideUnset {
		t.Fatalf("annotate: %+v %v", p, err)
	}
	if first, _ := n.pts.Series(ctx, n.owner, core.SeriesQuery{Channel: c.ID}); first.Rows[1].Cmnt != "" {
		t.Fatal("the other row with the same time was changed")
	}
	hide, empty := true, ""
	if p, err = n.pts.Annotate(ctx, n.admin, c.ID, second.Created, second.Seq, &empty, &hide); err != nil || p.Cmnt != "" || p.Hide != domain.HideTrue {
		t.Fatalf("admin: %+v %v", p, err)
	}
	if p, err = n.pts.Annotate(ctx, n.owner, c.ID, second.Created, second.Seq, nil, nil); err != nil || p.Hide != domain.HideTrue {
		t.Fatalf("no change: %+v %v", p, err)
	}
	long := strings.Repeat("あ", 65)
	var inv *domain.InvalidError
	if _, err := n.pts.Annotate(ctx, n.owner, c.ID, second.Created, second.Seq, &long, nil); !errors.As(err, &inv) {
		t.Fatalf("long comment: %v", err)
	}
	ok64 := strings.Repeat("あ", 64)
	if _, err := n.pts.Annotate(ctx, n.owner, c.ID, second.Created, second.Seq, &ok64, nil); err != nil {
		t.Fatalf("64 characters: %v", err)
	}
	for name, a := range map[string]domain.Actor{"other": n.other, "viewer": n.viewer, "anonymous": {}} {
		if _, err := n.pts.Annotate(ctx, a, c.ID, second.Created, second.Seq, nil, &hide); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := n.pts.Annotate(ctx, n.owner, c.ID, second.Created, second.Seq+100, nil, &hide); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("unknown row: %v", err)
	}
}

// TestChartDataExtras: timeline charts carry the thresholds of their shown
// fields, location and photo tiles the channel location or photo and no
// rows; other charts carry none of them.
func TestChartDataExtras(t *testing.T) {
	n := newNative(t, nil)
	ctx := t.Context()
	v := n.create(n.owner)
	c := v.Channel
	lat, lng, photo := 20.25, 10.5, "https://example.invalid/p.png"
	thresh := map[string]float64{"d2": 3, "d5": 9}
	if _, err := n.ch.Update(ctx, n.owner, c.ID, core.ChannelInput{Lat: &lat, Lng: &lng, PhotoID: &photo, Thresh: &thresh}); err != nil {
		t.Fatal(err)
	}
	n.ingest(c.ID, pt(time.Date(2026, 11, 30, 1, 0, 0, 0, time.UTC), map[int]float64{1: 1, 2: 0}))
	board := c.DefaultBoard
	mk := func(info domain.InfoType, typ string, opts map[string]any) int64 {
		t.Helper()
		raw, _ := json.Marshal(opts)
		ch, err := n.st.Boards().CreateChart(ctx, store.ChartCreate{BoardID: board, UserID: n.owner.UserID, Channel: c.ID,
			InfoType: info, Type: typ, Width: 4, Opts: raw, Now: t0})
		if err != nil {
			t.Fatal(err)
		}
		return ch.ID
	}
	line := mk(domain.InfoData, "line", map[string]any{"d1": "0", "d2": "1"})
	timeline := mk(domain.InfoData, "timeline", map[string]any{"d1": "0", "d2": "0"})
	loc := mk(domain.InfoLoc, "loc", nil)
	ph := mk(domain.InfoPhoto, "photo", nil)
	read := func(id int64) core.Series {
		t.Helper()
		s, err := n.bd.ChartData(ctx, n.owner, id, core.SeriesQuery{})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	if s := read(line); len(s.Rows) != 1 || s.Thresholds != nil || s.Location != nil || s.Photo != "" {
		t.Fatalf("line %+v", s)
	}
	if s := read(timeline); len(s.Rows) != 1 || len(s.Thresholds) != 2 || s.Thresholds["d1"] != 0.5 || s.Thresholds["d2"] != 3 {
		t.Fatalf("timeline %+v", s)
	}
	if s := read(loc); len(s.Rows) != 0 || s.Location == nil || *s.Location != [2]float64{10.5, 20.25} || s.Photo != "" || s.Thresholds != nil {
		t.Fatalf("loc %+v", s)
	}
	if s := read(ph); len(s.Rows) != 0 || s.Photo != photo || s.Location != nil {
		t.Fatalf("photo %+v", s)
	}
	// The other account cannot read the private board's tiles at all.
	if _, err := n.bd.ChartData(ctx, n.other, loc, core.SeriesQuery{}); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("other account: %v", err)
	}
}
