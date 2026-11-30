// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// seedRows stores n points with created 1..n in channel ch.
func (f *fixture) seedRows(ch int64, n int) {
	f.t.Helper()
	pts := make([]domain.Point, n)
	for i := range pts {
		pts[i].Created = int64(i + 1)
		pts[i].SetValue(0, float64(i))
	}
	if _, err := f.st.Points().Ingest(ctx(f.t), store.IngestBatch{Channel: ch, Points: pts, Now: t0.UnixMilli(), Day: "2026-11-30"}); err != nil {
		f.t.Fatal(err)
	}
}

func rangeRead(ch int64, each func(domain.Point) error) core.ReadRequest {
	return core.ReadRequest{Channel: ch, Creds: core.Credentials{ReadKey: param(readKey)},
		Start: param("1970-01-01T00:00:00Z"), End: param("2100-01-01T00:00:00Z"), Received: t0, Each: each}
}

// TestLargeReadStopsWhenCancelled: a range read whose context ends (the
// client went away) stops its query instead of reading every row.
func TestLargeReadStopsWhenCancelled(t *testing.T) {
	f := newFixture(t, nil)
	const total = 20_000
	f.seedRows(70001, total)
	c, cancel := context.WithCancel(context.Background())
	defer cancel()
	rows := 0
	_, err := f.dev.Read(c, rangeRead(70001, func(domain.Point) error {
		rows++
		if rows == 1 {
			cancel()
		} else {
			time.Sleep(time.Millisecond) // give the driver time to see the cancellation
		}
		return nil
	}))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled read = %v after %d rows", err, rows)
	}
	if rows >= total/2 {
		t.Fatalf("the query went on for %d of %d rows after the cancellation", rows, total)
	}
	// The same read without cancellation streams every row, newest first.
	rows = 0
	last := int64(total + 1)
	res, err := f.dev.Read(t.Context(), rangeRead(70001, func(p domain.Point) error {
		if p.Created >= last {
			return errors.New("not newest first")
		}
		last = p.Created
		rows++
		return nil
	}))
	if err != nil || res.Outcome != core.OK || rows != total || res.Points != nil {
		t.Fatalf("full read: %v %v, %d rows, %d collected", res.Outcome, err, rows, len(res.Points))
	}
}

// TestConcurrentLargeReads: with read.concurrent_large_reads = 1 a second
// range read waits while the first one runs and gives up when its context
// ends; latest-n reads are not limited.
func TestConcurrentLargeReads(t *testing.T) {
	f := newFixture(t, map[string]any{config.KeyReadConcurrentLargeReads: 1})
	f.seedRows(70001, 10)
	hold, holding := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		first := true
		_, err := f.dev.Read(context.Background(), rangeRead(70001, func(domain.Point) error {
			if first {
				first = false
				close(holding)
				<-hold
			}
			return nil
		}))
		done <- err
	}()
	<-holding
	c, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := f.dev.Read(c, rangeRead(70001, nil)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second large read = %v, want to wait until its deadline", err)
	}
	if d := time.Since(start); d < 100*time.Millisecond {
		t.Fatalf("second large read gave up after %v", d)
	}
	if rows := f.read(70001, t0, map[string]string{"n": "5"}); len(rows) != 5 {
		t.Fatalf("latest-n read while a large read runs: %d rows", len(rows))
	}
	close(hold)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if rows := f.read(70001, t0, map[string]string{"start": "1970-01-01T00:00:00Z", "end": "2100-01-01T00:00:00Z"}); len(rows) != 10 {
		t.Fatalf("large read after the first ended: %d rows", len(rows))
	}
}
