// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite_test

import (
	"database/sql"
	"errors"
	"math"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"
	"github.com/shunnag/tomoshibi/internal/store/storetest"
)

func open(t *testing.T) store.Store {
	t.Helper()
	db, err := sqlite.Open(t.Context(), sqlite.Options{Dir: t.TempDir(), NativeStart: storetest.NativeStart})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestConformance(t *testing.T) { storetest.Run(t, open) }

func TestMigrationIdempotentAndPragmas(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 2; i++ { // second open finds nothing to migrate
		db, err := sqlite.Open(t.Context(), sqlite.Options{Dir: dir})
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
		v, err := db.Maintenance().SchemaVersion(t.Context())
		if err != nil || v != sqlite.LatestVersion() {
			t.Fatalf("schema version %d, %v; want %d", v, err, sqlite.LatestVersion())
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(dir, sqlite.FileName))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	var av int
	var jm string
	if err := raw.QueryRow("PRAGMA auto_vacuum").Scan(&av); err != nil || av != 2 {
		t.Fatalf("auto_vacuum = %d, %v; want 2 (incremental)", av, err)
	}
	if err := raw.QueryRow("PRAGMA journal_mode").Scan(&jm); err != nil || jm != "wal" {
		t.Fatalf("journal_mode = %q, %v", jm, err)
	}
	for _, table := range []string{"audit_log", "uploads"} { // deferred (docs/ROADMAP.md)
		var n int
		_ = raw.QueryRow("SELECT count(*) FROM sqlite_master WHERE name = ?", table).Scan(&n)
		if n != 0 {
			t.Fatalf("deferred table %s exists", table)
		}
	}
}

func TestRefusesNewerSchema(t *testing.T) {
	dir := t.TempDir()
	db, err := sqlite.Open(t.Context(), sqlite.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(dir, sqlite.FileName))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("INSERT INTO schema_migrations(version, applied_at) VALUES (9999, 0)"); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()
	if _, err := sqlite.Open(t.Context(), sqlite.Options{Dir: dir}); err == nil {
		t.Fatal("opened a database with a newer schema")
	}
}

func TestDirectoryLock(t *testing.T) {
	dir := t.TempDir()
	db, err := sqlite.Open(t.Context(), sqlite.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sqlite.Open(t.Context(), sqlite.Options{Dir: dir}); !errors.Is(err, sqlite.ErrLocked) {
		t.Fatalf("second Open of a held directory: %v, want ErrLocked", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if err := db.Settings().Set(t.Context(), "read.max_rows", "1", 0, time.Now()); !errors.Is(err, sqlite.ErrClosed) {
		t.Fatalf("write after Close: %v, want ErrClosed", err)
	}
	db2, err := sqlite.Open(t.Context(), sqlite.Options{Dir: dir})
	if err != nil {
		t.Fatalf("Open after Close: %v", err)
	}
	_ = db2.Close()
}

var testNow = time.Date(2026, 11, 30, 3, 0, 5, 120_000_000, time.UTC)

func seedChannel(t *testing.T, s store.Store, id int64) {
	t.Helper()
	u, err := s.Users().ByEmail(t.Context(), "seed@example.invalid")
	if errors.Is(err, store.ErrNotFound) {
		u, err = s.Users().Create(t.Context(), store.UserCreate{Email: "seed@example.invalid", Now: testNow})
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Channels().Create(t.Context(), store.ChannelCreate{ID: id, UserID: u.ID, WriteKey: "a1b2c3d4e5f60718", ReadKey: "f0e1d2c3b4a59687", Now: testNow}); err != nil {
		t.Fatal(err)
	}
}

func onePoint(ch, created int64) store.IngestBatch {
	var p domain.Point
	p.Created = created
	p.SetValue(0, 1)
	return store.IngestBatch{Channel: ch, Points: []domain.Point{p}, Now: testNow.UnixMilli(), Day: "2026-11-30"}
}

// TestSeqSurvivesReopen: point sequence numbers keep increasing across a
// restart (they address rows and break ties, so they are never reused).
func TestSeqSurvivesReopen(t *testing.T) {
	dir := t.TempDir()
	all := store.PointQuery{Channel: 70001, From: math.MinInt64, To: math.MaxInt64}
	db, err := sqlite.Open(t.Context(), sqlite.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	seedChannel(t, db, 70001)
	for i := 0; i < 3; i++ {
		if _, err := db.Points().Ingest(t.Context(), onePoint(70001, int64(i))); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := db.Points().Query(t.Context(), all)
	if err != nil || len(rows) != 3 {
		t.Fatalf("rows = %d, %v", len(rows), err)
	}
	var maxBefore int64
	for _, r := range rows {
		maxBefore = max(maxBefore, r.Seq)
	}
	_ = db.Close()
	db, err = sqlite.Open(t.Context(), sqlite.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Points().Ingest(t.Context(), onePoint(70001, 99)); err != nil {
		t.Fatal(err)
	}
	rows, err = db.Points().Query(t.Context(), store.PointQuery{Channel: 70001, From: 99, To: 99})
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %d, %v", len(rows), err)
	}
	if rows[0].Seq <= maxBefore {
		t.Fatalf("seq after reopen %d not above %d", rows[0].Seq, maxBefore)
	}
}

// TestGroupCommitIsolation: a failing write that shares a batch with
// others never takes them down (each runs in its own savepoint).
func TestGroupCommitIsolation(t *testing.T) {
	s := open(t)
	seedChannel(t, s, 70001)
	u, _ := s.Users().ByEmail(t.Context(), "seed@example.invalid")
	const n = 64
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if i%2 == 0 {
				// Conflicting import: channel 70001 exists.
				_, _, errs[i] = s.Channels().Create(t.Context(), store.ChannelCreate{ID: 70001, UserID: u.ID, WriteKey: "k", ReadKey: "r", Now: testNow})
				return
			}
			_, errs[i] = s.Points().Ingest(t.Context(), onePoint(70001, int64(i)))
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if i%2 == 0 && !errors.Is(err, store.ErrConflict) {
			t.Fatalf("conflicting create %d: %v", i, err)
		}
		if i%2 == 1 && err != nil {
			t.Fatalf("ingest %d: %v", i, err)
		}
	}
	if c, _ := s.Points().Count(t.Context(), 70001); c != n/2 {
		t.Fatalf("%d points stored, want %d", c, n/2)
	}
}
