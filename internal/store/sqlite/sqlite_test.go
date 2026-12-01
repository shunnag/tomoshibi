// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite_test

import (
	"bytes"
	"database/sql"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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

// TestLookupHashes: user keys and board view tokens are looked up by their
// keyed hash (the column is filled on every write path), the stored plain
// key confirms the match, migration 0002 backfills existing rows, and a
// lost or replaced secrets.key (0600) is made again with every hash
// rebuilt at the next start.
func TestLookupHashes(t *testing.T) {
	dir := t.TempDir()
	ctx := t.Context()
	db, err := sqlite.Open(ctx, sqlite.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	const key, token = "0a1b2c3d4e5f607182", "f0e1d2c3b4a59687"
	now := time.Now()
	u, err := db.Users().Create(ctx, store.UserCreate{Email: "mac@example.invalid", UserKey: key, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	b, err := db.Boards().Create(ctx, store.BoardCreate{UserID: u.ID, Name: "b", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	tok := token
	if _, err := db.Boards().Update(ctx, b.ID, store.BoardPatch{ViewToken: &tok, Now: now}); err != nil {
		t.Fatal(err)
	}
	check := func(stage string, db *sqlite.DB) {
		t.Helper()
		if got, err := db.Users().ByUserKey(ctx, key); err != nil || got.ID != u.ID {
			t.Fatalf("%s: ByUserKey = %+v, %v", stage, got, err)
		}
		if got, err := db.Boards().ByViewToken(ctx, token); err != nil || got.ID != b.ID {
			t.Fatalf("%s: ByViewToken = %+v, %v", stage, got, err)
		}
		for _, wrong := range []string{key[:17], key + "0", "9f8e7d6c5b4a392817"} {
			if _, err := db.Users().ByUserKey(ctx, wrong); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("%s: ByUserKey(%q) = %v", stage, wrong, err)
			}
		}
	}
	check("new", db)
	// Changing and removing the key moves the hash with it.
	other := "9f8e7d6c5b4a392817"
	if _, err := db.Users().Update(ctx, u.ID, store.UserPatch{UserKey: &other}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Users().ByUserKey(ctx, key); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("old key still found: %v", err)
	}
	if got, err := db.Users().ByUserKey(ctx, other); err != nil || got.ID != u.ID {
		t.Fatalf("new key: %v", err)
	}
	k := key
	if _, err := db.Users().Update(ctx, u.ID, store.UserPatch{UserKey: &k}); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	raw := func() *sql.DB {
		r, err := sql.Open("sqlite", "file:"+filepath.Join(dir, sqlite.FileName))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := raw()
	var userMAC, boardMAC []byte
	if err := r.QueryRow("SELECT user_key_mac FROM users WHERE id = ?", u.ID).Scan(&userMAC); err != nil || len(userMAC) != 32 {
		t.Fatalf("user_key_mac = %x, %v", userMAC, err)
	}
	if err := r.QueryRow("SELECT view_token_mac FROM boards WHERE id = ?", b.ID).Scan(&boardMAC); err != nil || len(boardMAC) != 32 {
		t.Fatalf("view_token_mac = %x, %v", boardMAC, err)
	}
	// Back to a database as schema 1 left it: migration 0002 must fill the
	// hashes of the existing rows.
	for _, stmt := range []string{
		"DROP INDEX users_user_key_mac", "ALTER TABLE users DROP COLUMN user_key_mac",
		"DROP INDEX boards_view_token_mac", "ALTER TABLE boards DROP COLUMN view_token_mac",
		"DROP TABLE instance_meta", "DELETE FROM schema_migrations WHERE version = 2",
	} {
		if _, err := r.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	_ = r.Close()
	db, err = sqlite.Open(ctx, sqlite.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	check("after migration 0002", db)
	_ = db.Close()
	r = raw()
	var again []byte
	if err := r.QueryRow("SELECT user_key_mac FROM users WHERE id = ?", u.ID).Scan(&again); err != nil || !bytes.Equal(again, userMAC) {
		t.Fatalf("backfilled hash %x, want %x (%v)", again, userMAC, err)
	}
	_ = r.Close()

	// A lost secret: a new one is made (mode 0600) and the hashes follow.
	secret := filepath.Join(dir, sqlite.SecretsName)
	if err := os.Remove(secret); err != nil {
		t.Fatal(err)
	}
	db, err = sqlite.Open(ctx, sqlite.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	check("new secret", db)
	_ = db.Close()
	if fi, err := os.Stat(secret); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) || fi.Size() != 32 {
		t.Fatalf("secrets.key: %v, %v", fi, err)
	}
	r = raw()
	if err := r.QueryRow("SELECT user_key_mac FROM users WHERE id = ?", u.ID).Scan(&again); err != nil || bytes.Equal(again, userMAC) {
		t.Fatalf("hash not rebuilt with the new secret: %x (%v)", again, err)
	}
	_ = r.Close()
	// A damaged secret is refused, not silently replaced.
	if err := os.WriteFile(secret, []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlite.Open(ctx, sqlite.Options{Dir: dir}); err == nil || !strings.Contains(err.Error(), sqlite.SecretsName) {
		t.Fatalf("damaged secret: %v", err)
	}
}

// --- last-data ---

// TestStoredSetting: the restore command reads a stored setting of the
// instance it replaces without opening the store: from a cleanly closed
// database (read as immutable: no -wal or -shm file appears beside it)
// and from one with a write-ahead log; a setting that is not stored is
// not found, and a directory without a database is an error. The job
// marks survive a reopen.
func TestStoredSetting(t *testing.T) {
	dir := t.TempDir()
	db, err := sqlite.Open(t.Context(), sqlite.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Settings().Set(t.Context(), "backup.dir", `"mybackups"`, 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.Maintenance().SetJobMark(t.Context(), "retention.trusted", 42); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := sqlite.StoredSetting(t.Context(), dir, "backup.dir"); err != nil || !ok || v != `"mybackups"` {
		t.Fatalf("with a write-ahead log: %q %t %v", v, ok, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := sqlite.StoredSetting(t.Context(), dir, "backup.dir"); err != nil || !ok || v != `"mybackups"` {
		t.Fatalf("closed: %q %t %v", v, ok, err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(filepath.Join(dir, sqlite.FileName+suffix)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s beside the closed database: %v", suffix, err)
		}
	}
	if _, ok, err := sqlite.StoredSetting(t.Context(), dir, "site.name"); err != nil || ok {
		t.Fatalf("a setting that is not stored: %t %v", ok, err)
	}
	if _, _, err := sqlite.StoredSetting(t.Context(), t.TempDir(), "backup.dir"); err == nil {
		t.Fatal("no database: no error")
	}
	db, err = sqlite.Open(t.Context(), sqlite.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if v, ok, err := db.Maintenance().JobMark(t.Context(), "retention.trusted"); err != nil || !ok || v != 42 {
		t.Fatalf("job mark after a reopen: %d %t %v", v, ok, err)
	}
}

// --- end last-data ---
