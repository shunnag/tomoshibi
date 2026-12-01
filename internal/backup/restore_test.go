// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

// fixture writes the same VACUUM INTO copy and archive as the admin endpoint.
func restoreFixture(t *testing.T) (dir, archive string) {
	t.Helper()
	dir = t.TempDir()
	db, err := sqlite.Open(t.Context(), sqlite.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Settings().Set(t.Context(), "site.name", `"Test station"`, 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ConfigName), []byte("# test configuration\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	manager := New(Options{DataDir: dir, Snapshot: db.Maintenance().Snapshot})
	info, err := manager.Create(t.Context(), KindManual)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return dir, filepath.Join(manager.Dir(), info.Name)
}

// restoreTo runs Restore without a free-space bound and returns the
// retained previous directory.
func restoreTo(t *testing.T, from, data string, force bool) (string, error) {
	t.Helper()
	res, err := Restore(t.Context(), RestoreOptions{From: from, Data: data, Force: force})
	return res.Previous, err
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRestore(t *testing.T) {
	src, archive := restoreFixture(t)
	for _, tc := range []struct{ name, from string }{
		{"archive", archive}, {"directory", src}, {"snapshot", filepath.Join(src, DatabaseName)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// SQLite URI metacharacters in the staging parent must stay literal.
			parent := filepath.Join(t.TempDir(), "station#%23")
			if err := os.Mkdir(parent, 0o700); err != nil {
				t.Fatal(err)
			}
			data := filepath.Join(parent, "restored data")
			if tc.name == "archive" {
				if err := os.Mkdir(data, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			previous, err := restoreTo(t, tc.from, data, false)
			if err != nil || previous != "" {
				t.Fatalf("restore: previous=%q err=%v", previous, err)
			}
			for _, name := range []string{ConfigName, SecretsName} {
				if !bytes.Equal(readFile(t, filepath.Join(src, name)), readFile(t, filepath.Join(data, name))) {
					t.Errorf("%s changed", name)
				}
			}
			for name, perm := range map[string]os.FileMode{"": 0o700, DatabaseName: 0o600, SecretsName: 0o600, ConfigName: 0o600} {
				fi, err := os.Stat(filepath.Join(data, name))
				if err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != perm) {
					t.Fatalf("%q mode: %v, %v", name, fi, err)
				}
			}
			db, err := sqlite.Open(t.Context(), sqlite.Options{Dir: data})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = db.Close() }()
			setting, err := db.Settings().Get(t.Context(), "site.name")
			if err != nil || setting.Value != `"Test station"` {
				t.Errorf("restored setting = %+v, %v", setting, err)
			}
		})
	}
}

func changeSnapshot(t *testing.T, dir, stmt string) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(stmt); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreRejectsInvalidBackup(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		damage     func(*testing.T, string)
	}{
		{"corrupt database", "integrity_check", func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, DatabaseName), []byte("damaged db"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"failed integrity check", "CHECK constraint failed", func(t *testing.T, dir string) {
			changeSnapshot(t, dir, "CREATE TABLE probe (n INTEGER CHECK(n > 0)); PRAGMA ignore_check_constraints=ON; INSERT INTO probe VALUES (-1)")
		}},
		{"empty database", "schema", func(t *testing.T, dir string) {
			if err := os.Truncate(filepath.Join(dir, DatabaseName), 0); err != nil {
				t.Fatal(err)
			}
		}},
		{"newer schema", "newer", func(t *testing.T, dir string) {
			changeSnapshot(t, dir, "INSERT INTO schema_migrations VALUES (9999, 0)")
		}},
		{"sealed setting without key", SecretsName, func(t *testing.T, dir string) {
			changeSnapshot(t, dir, `INSERT INTO settings(key,value,updated_at) VALUES ('smtp.password','"sealed:v1:AAAA"',0)`)
			if err := os.Remove(filepath.Join(dir, SecretsName)); err != nil {
				t.Fatal(err)
			}
		}},
		{"notification without key", SecretsName, func(t *testing.T, dir string) {
			changeSnapshot(t, dir, `INSERT INTO notify_targets(id,user_id,service,param_enc,created) VALUES (1,1,'email',X'AB',0)`)
			if err := os.Remove(filepath.Join(dir, SecretsName)); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, _ := restoreFixture(t)
			tc.damage(t, src)
			parent := t.TempDir()
			data := filepath.Join(parent, "old")
			if err := os.Mkdir(data, 0o700); err != nil {
				t.Fatal(err)
			}
			// A Tomoshibi data directory (--force replaces no other).
			marker := filepath.Join(data, DatabaseName)
			if err := os.WriteFile(marker, []byte("untouched"), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := restoreTo(t, src, data, true); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("restore: %v, want %q", err, tc.want)
			}
			if string(readFile(t, marker)) != "untouched" {
				t.Error("destination changed")
			}
			if entries, err := os.ReadDir(parent); err != nil || len(entries) != 1 {
				t.Errorf("temporary files left behind: %v, %v", entries, err)
			}
		})
	}
}

func TestRestoreWithoutEncryptedData(t *testing.T) {
	src, _ := restoreFixture(t)
	changeSnapshot(t, src, `INSERT INTO settings(key,value,updated_at) VALUES ('smtp.password','"legacy plaintext"',0)`)
	for _, name := range []string{SecretsName, ConfigName} {
		if err := os.Remove(filepath.Join(src, name)); err != nil {
			t.Fatal(err)
		}
	}
	data := filepath.Join(t.TempDir(), "data")
	if _, err := restoreTo(t, src, data, false); err != nil {
		t.Fatal(err)
	}
	if len(readFile(t, filepath.Join(data, SecretsName))) != 32 {
		t.Errorf("missing generated key")
	}
	if _, err := os.Stat(filepath.Join(src, SecretsName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("restore changed the input backup: %v", err)
	}
}

func TestRestoreMigratesOnlyTheCopy(t *testing.T) {
	src := t.TempDir()
	// Rebuild a schema-1 snapshot from the original, immutable migration.
	initSQL := readFile(t, filepath.Join("..", "store", "sqlite", "migrations", "0001_init.sql"))
	changeSnapshot(t, src, string(initSQL))
	changeSnapshot(t, src, `CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL);
		INSERT INTO schema_migrations VALUES (1, 0)`)
	before := readFile(t, filepath.Join(src, DatabaseName))
	data := t.TempDir()
	if _, err := restoreTo(t, src, data, false); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, readFile(t, filepath.Join(src, DatabaseName))) {
		t.Fatal("source database changed during migration")
	}
	db, err := sql.Open("sqlite", filepath.Join(data, DatabaseName))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var version int
	if err := db.QueryRow("SELECT MAX(version) FROM schema_migrations").Scan(&version); err != nil || version != sqlite.LatestVersion() {
		t.Fatalf("restored schema = %d, %v", version, err)
	}
}

func TestRestorePopulatedAndLocked(t *testing.T) {
	data, archive := restoreFixture(t)
	original := readFile(t, archive)
	if _, err := restoreTo(t, archive, data, false); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("restore over existing store: %v", err)
	}
	live, err := sqlite.Open(t.Context(), sqlite.Options{Dir: data})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = live.Close() }()
	for _, force := range []bool{false, true} {
		if _, err := restoreTo(t, archive, data, force); !errors.Is(err, sqlite.ErrLocked) {
			t.Fatalf("force=%t: %v", force, err)
		}
	}
	if err := live.Maintenance().Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := live.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "old-data"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	previous, err := restoreTo(t, archive, data, true)
	if err != nil {
		t.Fatal(err)
	}
	// data was allocated by TempDir. Its retired sibling is ours to remove.
	t.Cleanup(func() { _ = os.RemoveAll(previous) })
	if previous == "" || string(readFile(t, filepath.Join(previous, "old-data"))) != "keep" {
		t.Fatalf("previous directory: %q", previous)
	}
	if _, err := os.Stat(filepath.Join(data, "old-data")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("old file in restored directory: %v", err)
	}
	// The backups go with the restored data (the archive has none).
	if got := readFile(t, filepath.Join(data, "backups", filepath.Base(archive))); !bytes.Equal(original, got) {
		t.Error("original archive changed or not carried over")
	}
	if _, err := os.Stat(filepath.Join(previous, "backups")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("backups left in the previous data: %v", err)
	}
}

func TestRestoreArchiveValidation(t *testing.T) {
	_, archive := restoreFixture(t)
	parent := t.TempDir()
	data := filepath.Join(parent, "restored")
	bad := filepath.Join(parent, "bad.tar.gz")
	b := readFile(t, archive)
	b[len(b)-8] ^= 1 // damage the gzip checksum after a valid tar EOF
	if err := os.WriteFile(bad, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := restoreTo(t, bad, data, false); !errors.Is(err, gzip.ErrChecksum) {
		t.Fatalf("bad gzip checksum: %v", err)
	}
	for _, header := range []tar.Header{
		{Name: "../outside", Typeflag: tar.TypeReg},
		{Name: DatabaseName, Typeflag: tar.TypeSymlink, Linkname: "../outside"},
	} {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		if err := errors.Join(tw.WriteHeader(&header), tw.Close(), gz.Close()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(bad, buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := restoreTo(t, bad, data, false); err == nil {
			t.Fatalf("accepted archive header %+v", header)
		}
	}
	if _, err := os.Stat(data); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid archive created destination: %v", err)
	}
}
