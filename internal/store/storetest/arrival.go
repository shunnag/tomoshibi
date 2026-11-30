// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package storetest

import (
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
)

// testLastArrival: the newest arrival of an ingest over all channels; 0
// before any; imported rows do not count (they bypass LastPost).
func testLastArrival(t *testing.T, open Opener) {
	s := open(t)
	last := func() int64 {
		t.Helper()
		n, err := s.Maintenance().LastArrival(ctx(t))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := last(); n != 0 {
		t.Fatalf("empty store: %d", n)
	}
	ca := channelFor(t, s, 70001)
	a, b := ca.ID, channelFor2(t, s, 70002)
	if n := last(); n != 0 {
		t.Fatalf("channels without data: %d", n)
	}
	ingest(t, s, batchAt(a, nowMs+5000, pt(100, 1)))
	ingest(t, s, batchAt(b, nowMs, pt(200, 2)))
	if n := last(); n != nowMs+5000 {
		t.Fatalf("after two channels: %d, want %d", n, nowMs+5000)
	}
	batch, err := s.Imports().CreateBatch(ctx(t), domain.ImportBatch{UserID: ca.UserID, Channel: b, SHA256: []byte("sha-arrival"),
		Filename: "x.csv", State: domain.ImportPreview, Created: now.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Imports().AppendRows(ctx(t), batch.ID, []domain.Point{pt(300, 3)}, false); err != nil {
		t.Fatal(err)
	}
	if n := last(); n != nowMs+5000 {
		t.Fatalf("after an import: %d, want %d", n, nowMs+5000)
	}
}
