// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package storetest

import (
	"os"
	"path/filepath"
	"runtime"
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

// testJobMarks: a mark of the background jobs is unset until it is
// stored, then reads back the last value stored under its name; names are
// independent.
func testJobMarks(t *testing.T, open Opener) {
	s := open(t)
	mark := func(name string) (int64, bool) {
		t.Helper()
		v, ok, err := s.Maintenance().JobMark(ctx(t), name)
		if err != nil {
			t.Fatal(err)
		}
		return v, ok
	}
	set := func(name string, v int64) {
		t.Helper()
		if err := s.Maintenance().SetJobMark(ctx(t), name, v); err != nil {
			t.Fatal(err)
		}
	}
	if v, ok := mark("retention.trusted"); ok || v != 0 {
		t.Fatalf("unset mark: %d %t", v, ok)
	}
	set("retention.trusted", nowMs)
	set("retention.base", nowMs-1)
	set("retention.trusted", nowMs+60_000)
	if v, ok := mark("retention.trusted"); !ok || v != nowMs+60_000 {
		t.Fatalf("mark after two writes: %d %t", v, ok)
	}
	if v, ok := mark("retention.base"); !ok || v != nowMs-1 {
		t.Fatalf("second mark: %d %t", v, ok)
	}
	set("negative", -5)
	if v, ok := mark("negative"); !ok || v != -5 {
		t.Fatalf("negative mark: %d %t", v, ok)
	}
}

// testSnapshotIntoEmptyFile: Snapshot takes an empty file created
// beforehand and keeps its mode (backups create it 0600 so that the
// uncompressed copy is never readable by others); a file that is not
// empty is still refused.
func testSnapshotIntoEmptyFile(t *testing.T, open Opener) {
	s := open(t)
	channelFor(t, s, 70001)
	path := filepath.Join(t.TempDir(), "snap.db")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Maintenance().Snapshot(ctx(t), path); err != nil {
		t.Fatalf("Snapshot into an empty file: %v", err)
	}
	fi, err := os.Stat(path)
	if err != nil || fi.Size() == 0 || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("snapshot file: %v %v", fi, err)
	}
	if err := s.Maintenance().Snapshot(ctx(t), path); err == nil {
		t.Fatal("Snapshot overwrote an existing file")
	}
}
