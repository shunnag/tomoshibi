// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core_test

import (
	"bytes"
	"math"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

func TestWriteCSV(t *testing.T) {
	n := newNative(t, nil)
	ctx := t.Context()
	c := n.create(n.owner).Channel
	fields := domain.DefaultFields()
	fields[0].Name = "=temp, °C"
	fields[1].Name = "湿度"
	name := "x"
	if _, err := n.ch.Update(ctx, n.owner, c.ID, core.ChannelInput{Name: &name, Fields: &fields}); err != nil {
		t.Fatal(err)
	}
	c, _ = n.st.Channels().Get(ctx, c.ID)
	p1 := pt(t0, map[int]float64{1: 21.5, 2: 40})
	p1.Cmnt = "-ok \"quoted\""
	p2 := pt(t0.Add(time.Second), map[int]float64{2: 0.1})
	p2.HasLoc, p2.Lat, p2.Lng = true, 139.25, 0
	n.ingest(c.ID, p1, p2)
	hide := true
	if _, err := n.st.Points().Annotate(ctx, c.ID, p2.Created, store.Annotation{Hide: &hide}); err != nil {
		t.Fatal(err)
	}
	q := store.ScanQuery{Channel: c.ID, From: math.MinInt64, To: math.MaxInt64}
	var buf bytes.Buffer
	if err := core.WriteCSV(ctx, n.st.Points(), c, q, core.CSVOptions{UTC: true}, &buf); err != nil {
		t.Fatal(err)
	}
	want := "\xef\xbb\xbfcreated,\"=temp, °C\",湿度,d3,d4,d5,d6,d7,d8,lat,lng,cmnt\r\n" +
		"2026-11-30T03:00:05.120Z,21.5,40,,,,,,,,,\"-ok \"\"quoted\"\"\"\r\n" +
		"2026-11-30T03:00:06.120Z,,0.1,,,,,,,139.25,0,\r\n"
	if buf.String() != want {
		t.Fatalf("utc:\n%q\nwant\n%q", buf.String(), want)
	}
	buf.Reset()
	jst := time.FixedZone("JST", 9*3600)
	if err := core.WriteCSV(ctx, n.st.Points(), c, q, core.CSVOptions{Location: jst, HideColumn: true, SpreadsheetSafe: true}, &buf); err != nil {
		t.Fatal(err)
	}
	want = "\xef\xbb\xbfcreated,\"'=temp, °C\",湿度,d3,d4,d5,d6,d7,d8,lat,lng,hide,cmnt\r\n" +
		"2026-11-30 12:00:05.120,21.5,40,,,,,,,,,,\"'-ok \"\"quoted\"\"\"\r\n" +
		"2026-11-30 12:00:06.120,,0.1,,,,,,,139.25,0,1,\r\n"
	if buf.String() != want {
		t.Fatalf("local:\n%q\nwant\n%q", buf.String(), want)
	}
}

func TestExportBounds(t *testing.T) {
	n := newNative(t, nil)
	from, to, err := n.pts.ExportBounds("2026-11-30", "2026-11-30", true)
	if err != nil || from.UTC().Format(time.RFC3339Nano) != "2026-11-29T15:00:00Z" || to.UTC().Format(time.RFC3339Nano) != "2026-11-30T14:59:59.999Z" {
		t.Fatalf("local day: %v %v %v", from, to, err)
	}
	from, to, err = n.pts.ExportBounds("2026-11-30T01:02:03.004Z", "", false)
	if err != nil || from.UnixMilli() != time.Date(2026, 11, 30, 1, 2, 3, 4e6, time.UTC).UnixMilli() || to != nil {
		t.Fatalf("instant: %v %v %v", from, to, err)
	}
	if _, _, err := n.pts.ExportBounds("someday", "", false); err == nil {
		t.Fatal("garbage accepted")
	}
	if _, _, err := n.pts.ExportBounds("2026-12-01", "2026-11-30", false); err == nil {
		t.Fatal("reversed range accepted")
	}
}
