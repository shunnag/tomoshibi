// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite_test

import (
	"math"
	"os"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

// TestPerfQuick is the quick performance check of milestone M1 (the bench/
// suite is deferred): a newest-first read of 3000 rows from a channel that
// holds 1,000,000 rows, and one ingest of 3000 points. It runs only with
// TOMOSHIBI_PERF=1 (and is meant to run without -race):
//
//	TOMOSHIBI_PERF=1 go test -run TestPerfQuick -v ./internal/store/sqlite
func TestPerfQuick(t *testing.T) {
	if os.Getenv("TOMOSHIBI_PERF") != "1" {
		t.Skip("set TOMOSHIBI_PERF=1 to run the performance check")
	}
	db, err := sqlite.Open(t.Context(), sqlite.Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	seedChannel(t, db, 70001)
	seedChannel(t, db, 70002)
	const total, chunk = 1_000_000, 10_000
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	t0 := time.Now()
	for done := 0; done < total; done += chunk {
		pts := make([]domain.Point, chunk)
		for i := range pts {
			n := done + i
			pts[i].Created = start + int64(n)*1000
			pts[i].SetValue(0, float64(n%1000)/10)
			pts[i].SetValue(1, float64(n%97))
		}
		if _, err := db.Points().Ingest(t.Context(), store.IngestBatch{Channel: 70001, Points: pts, Now: time.Now().UnixMilli(), Day: "2026-11-30"}); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("loaded %d rows in %v", total, time.Since(t0).Round(time.Millisecond))
	q := store.PointQuery{Channel: 70001, From: math.MinInt64, To: math.MaxInt64, Limit: 3000}
	var best time.Duration
	for i := 0; i < 5; i++ {
		t1 := time.Now()
		rows, err := db.Points().Query(t.Context(), q)
		d := time.Since(t1)
		if err != nil || len(rows) != 3000 || rows[0].Created != start+int64(total-1)*1000 {
			t.Fatalf("read: %d rows, %v", len(rows), err)
		}
		if i == 0 || d < best {
			best = d
		}
		t.Logf("read n=3000 of %d rows, run %d: %v", total, i+1, d.Round(time.Microsecond))
	}
	if best > 200*time.Millisecond {
		t.Errorf("read n=3000 took %v, budget 200 ms", best)
	}
	pts := make([]domain.Point, 3000)
	for i := range pts {
		pts[i].Created = start + int64(i)
		for f := 0; f < 8; f++ {
			pts[i].SetValue(f, -1.2345678901234567e+300)
		}
		pts[i].HasLoc, pts[i].Lat, pts[i].Lng = true, 35.6, 139.7
		pts[i].Cmnt = "0123456789012345678901234567890123456789012345678901234567890123"
	}
	t2 := time.Now()
	out, err := db.Points().Ingest(t.Context(), store.IngestBatch{Channel: 70002, Points: pts, Now: time.Now().UnixMilli(), Day: "2026-11-30"})
	d := time.Since(t2)
	if err != nil || out.Stored != 3000 {
		t.Fatalf("ingest: %+v, %v", out, err)
	}
	t.Logf("ingest of 3000 maximal points: %v", d.Round(time.Microsecond))
	if d > time.Second {
		t.Errorf("ingest of 3000 points took %v, budget 1 s", d)
	}
}
