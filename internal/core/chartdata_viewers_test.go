// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// TestChartDataForViewers: chart data read by anyone other than the
// board's owner or an administrator (members and anonymous visitors of a
// public board, kiosk links) carries only what the chart shows: its own
// fields, at most its n rows, no hidden rows, locations only on maps,
// comments only for the types that draw them, no range reads, a date only
// on date-picker charts, and the chart object names only the charted
// fields. The owner and administrators read everything (security review:
// chart data on public boards).
func TestChartDataForViewers(t *testing.T) {
	n := newNative(t, nil)
	ctx := t.Context()
	c := n.create(n.owner).Channel
	bd := c.DefaultBoard
	public := domain.VisibilityPublic
	if _, err := n.st.Boards().Update(ctx, bd, store.BoardPatch{Visibility: &public, Now: t0}); err != nil {
		t.Fatal(err)
	}
	fields := c.Fields
	fields[0].Name, fields[1].Name = "temperature", "secret-occupancy"
	if _, err := n.st.Channels().Update(ctx, c.ID, store.ChannelPatch{Fields: &fields, Now: t0}); err != nil {
		t.Fatal(err)
	}
	base := t0.Add(-time.Hour)
	var pts []domain.Point
	for i := range 10 {
		p := pt(base.Add(time.Duration(i)*time.Minute), map[int]float64{1: float64(i), 2: 100 + float64(i)})
		p.HasLoc, p.Lat, p.Lng, p.Cmnt = true, 35.5, 139.5, fmt.Sprintf("c%d", i)
		pts = append(pts, p)
	}
	n.ingest(c.ID, pts...)
	all, err := n.pts.Series(ctx, n.owner, core.SeriesQuery{Channel: c.ID, N: 10})
	if err != nil || len(all.Rows) != 10 {
		t.Fatalf("rows %d %v", len(all.Rows), err)
	}
	hide := true
	if _, err := n.pts.Annotate(ctx, n.owner, c.ID, all.Rows[0].Created, all.Rows[0].Seq, nil, &hide); err != nil {
		t.Fatal(err)
	}
	newestVisible := all.Rows[1].Created
	mk := func(typ, opts string) int64 {
		t.Helper()
		ch, err := n.st.Boards().CreateChart(ctx, store.ChartCreate{BoardID: bd, UserID: n.owner.UserID, Channel: c.ID,
			InfoType: domain.InfoData, Type: typ, Width: 4, Opts: []byte(opts), Now: t0})
		if err != nil {
			t.Fatal(err)
		}
		return ch.ID
	}
	line := mk("line", `{"d1":"0","d2":"none","n":5}`)
	dated := mk("line", `{"d1":"0","n":5,"datepick":true}`)
	list := mk("list", `{"n":20}`)
	listD1 := mk("list", `{"d1":"0","n":20}`)
	mapChart := mk("map", `{"d1":"0","n":20}`)
	timeline := mk("timeline", `{"d1":"0","n":20}`)
	gauge := mk("gauge", `{"d1":"0"}`)
	every := []int{1, 2, 3, 4, 5, 6, 7, 8}
	from, to := base.Add(-24*time.Hour), base.Add(24*time.Hour)

	kiosk := domain.Actor{Session: domain.SessionKioskLink, BoardID: bd}
	for name, a := range map[string]domain.Actor{"anonymous": {}, "kiosk": kiosk, "member": n.other} {
		read := func(id int64, q core.SeriesQuery) []domain.Point {
			t.Helper()
			s, err := n.bd.ChartData(ctx, a, id, q)
			if err != nil {
				t.Fatalf("%s: chart %d %+v: %v", name, id, q, err)
			}
			for _, p := range s.Rows {
				if p.Hide != domain.HideUnset {
					t.Errorf("%s: chart %d: row %d carries its hide flag %v", name, id, p.Created, p.Hide)
				}
			}
			return s.Rows
		}
		check := func(label string, rows []domain.Point, count int, mask uint8, loc, comment bool) {
			t.Helper()
			if len(rows) != count {
				t.Errorf("%s: %s: %d rows, want %d", name, label, len(rows), count)
			}
			for _, p := range rows {
				if p.Has != mask || p.HasLoc != loc || (p.Cmnt != "") != comment {
					t.Errorf("%s: %s: row %d has fields %08b location %v comment %q", name, label, p.Created, p.Has, p.HasLoc, p.Cmnt)
				}
			}
		}
		// The line chart: d1 only whatever fields are asked, at most its n.
		check("line, fields 1..8, n 3000", read(line, core.SeriesQuery{Fields: every, N: 3000}), 5, 1, false, true)
		check("line, fields 2", read(line, core.SeriesQuery{Fields: []int{2}}), 5, 1, false, true)
		check("line, n 2", read(line, core.SeriesQuery{N: 2}), 2, 1, false, true)
		// A list without fields shows whole rows, but not the hidden one.
		check("list", read(list, core.SeriesQuery{}), 9, 3, false, true)
		check("list of d1", read(listD1, core.SeriesQuery{Fields: every}), 9, 1, false, true)
		// The map keeps the locations it draws.
		check("map", read(mapChart, core.SeriesQuery{Fields: every}), 9, 1, true, true)
		// Timelines and gauges draw no comments; a gauge shows the newest rows.
		check("timeline", read(timeline, core.SeriesQuery{}), 9, 1, false, false)
		g := read(gauge, core.SeriesQuery{N: 1, Skip: 5})
		check("gauge", g, 1, 1, false, false)
		if len(g) == 1 && g[0].Created != newestVisible {
			t.Errorf("%s: gauge skipped to %d", name, g[0].Created)
		}
		// No range reads; a date only on a date-picker chart.
		var inv *domain.InvalidError
		if _, err := n.bd.ChartData(ctx, a, line, core.SeriesQuery{Mode: "range", From: &from, To: &to, Fields: every}); !errors.As(err, &inv) {
			t.Errorf("%s: range read: %v", name, err)
		}
		if _, err := n.bd.ChartData(ctx, a, line, core.SeriesQuery{From: &from}); !errors.As(err, &inv) {
			t.Errorf("%s: open range read: %v", name, err)
		}
		if _, err := n.bd.ChartData(ctx, a, line, core.SeriesQuery{Date: "2026-11-30"}); !errors.As(err, &inv) {
			t.Errorf("%s: date read of a count chart: %v", name, err)
		}
		check("date-picker chart", read(dated, core.SeriesQuery{Date: "2026-11-30"}), 9, 1, false, true)
		// The chart objects name only the charted fields.
		views, err := n.bd.ChartViews(ctx, a, bd)
		if err != nil {
			t.Fatal(err)
		}
		mine := map[int64]string{line: "", dated: "", list: "secret-occupancy", listD1: "", mapChart: "", timeline: "", gauge: ""}
		for _, v := range views {
			want, ok := mine[v.Chart.ID]
			if !ok {
				continue // a default chart of the board
			}
			if v.Fields[0].Name != "temperature" || v.Fields[1].Name != want {
				t.Errorf("%s: chart %d (%s) names %q %q", name, v.Chart.ID, v.Chart.Type, v.Fields[0].Name, v.Fields[1].Name)
			}
		}
		// --- last-data: the single chart object (GET /charts/{id}) follows the list ---
		for id, want := range mine {
			v, err := n.bd.ChartView(ctx, a, id)
			if err != nil {
				t.Fatalf("%s: chart view %d: %v", name, id, err)
			}
			if v.Fields[0].Name != "temperature" || v.Fields[1].Name != want {
				t.Errorf("%s: chart view %d (%s) names %q %q", name, id, v.Chart.Type, v.Fields[0].Name, v.Fields[1].Name)
			}
		}
		// --- end last-data ---
	}

	// The owner and administrators read everything they ask for.
	for name, a := range map[string]domain.Actor{"owner": n.owner, "admin": n.admin} {
		s, err := n.bd.ChartData(ctx, a, line, core.SeriesQuery{Fields: []int{2}, N: 3000})
		if err != nil || len(s.Rows) != 9 || s.Rows[0].Has != 2 || !s.Rows[0].HasLoc {
			t.Errorf("%s: line, fields 2: %d rows %+v %v", name, len(s.Rows), s.Rows, err)
		}
		if s, err := n.bd.ChartData(ctx, a, list, core.SeriesQuery{}); err != nil || len(s.Rows) != 10 {
			t.Errorf("%s: list: %d rows %v", name, len(s.Rows), err)
		}
		if s, err := n.bd.ChartData(ctx, a, line, core.SeriesQuery{Mode: "range", From: &from, To: &to}); err != nil || len(s.Rows) != 9 {
			t.Errorf("%s: range: %d rows %v", name, len(s.Rows), err)
		}
		views, err := n.bd.ChartViews(ctx, a, bd)
		if err != nil || len(views) == 0 || views[0].Fields[1].Name != "secret-occupancy" {
			t.Errorf("%s: chart views %+v %v", name, views, err)
		}
		// --- last-data ---
		if v, err := n.bd.ChartView(ctx, a, line); err != nil || v.Fields[1].Name != "secret-occupancy" {
			t.Errorf("%s: chart view %+v %v", name, v, err)
		}
		// --- end last-data ---
	}
}
