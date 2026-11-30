// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite_test

import (
	"database/sql"
	"path/filepath"
	"testing"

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
