// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package backup

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

// Carry-over of restore --force (review: it stopped at the first entry
// that could not be moved, and carried only the folder named backups).

// carryData returns a Tomoshibi data directory with the given files
// (slash-separated paths) and backup.dir stored as stored ("" = unset).
func carryData(t *testing.T, stored string, files map[string]string) string {
	t.Helper()
	data := filepath.Join(t.TempDir(), "data")
	db, err := sqlite.Open(t.Context(), sqlite.Options{Dir: data})
	if err != nil {
		t.Fatal(err)
	}
	if stored != "" {
		if err := db.Settings().Set(t.Context(), "backup.dir", stored, 0, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		p := filepath.Join(data, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return data
}

func forceRestore(t *testing.T, data string, pinned *string) (Result, error) {
	t.Helper()
	src, _ := restoreFixture(t)
	if err := os.Remove(filepath.Join(src, ConfigName)); err != nil {
		t.Fatal(err)
	}
	res, err := Restore(t.Context(), RestoreOptions{From: src, Data: data, Force: true, BackupDir: pinned})
	if res.Previous != "" {
		t.Cleanup(func() { _ = os.RemoveAll(res.Previous) })
	}
	return res, err
}

// TestRestoreCarryTriesEveryEntry: an entry that cannot be moved (backups
// as a mount point: EBUSY; acme: another error) is reported in a
// *CarryError after the restore has completed, and every other entry is
// still carried.
func TestRestoreCarryTriesEveryEntry(t *testing.T) {
	data := carryData(t, "", map[string]string{"backups/a": "a", "acme/b": "b", "tls/c": "c", "tomoshibi.toml": "# kept\n"})
	old := rename
	t.Cleanup(func() { rename = old })
	rename = func(from, to string) error {
		switch filepath.Base(from) {
		case "backups":
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EBUSY}
		case "acme":
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EACCES}
		}
		return old(from, to)
	}
	res, err := forceRestore(t, data, nil)
	var ce *CarryError
	if !errors.As(err, &ce) {
		t.Fatalf("restore: %v, want a *CarryError", err)
	}
	if !slices.Equal(ce.Carried, []string{"tls", ConfigName}) || !slices.Equal(res.Carried, ce.Carried) {
		t.Fatalf("carried %v (result %v)", ce.Carried, res.Carried)
	}
	if len(ce.NotCarried) != 2 || ce.NotCarried[0].Name != "backups" || !ce.NotCarried[0].MountPoint ||
		ce.NotCarried[1].Name != "acme" || ce.NotCarried[1].MountPoint || !errors.Is(err, syscall.EACCES) {
		t.Fatalf("not carried %+v", ce.NotCarried)
	}
	if ce.Data != data || ce.Previous != res.Previous {
		t.Fatalf("error names %s and %s", ce.Data, ce.Previous)
	}
	for _, p := range []string{filepath.Join(data, "tls", "c"), filepath.Join(data, ConfigName), filepath.Join(data, DatabaseName),
		filepath.Join(res.Previous, "backups", "a"), filepath.Join(res.Previous, "acme", "b")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
}

// TestRestoreCarriesStoredBackupDir: backup.dir stored through the admin
// settings (within the data directory) is carried with its archives, a
// nested one by its top folder; a stored value outside the data
// directory or inside a reserved folder (the server uses the default
// then) carries nothing more, and other entries stay in Previous.
func TestRestoreCarriesStoredBackupDir(t *testing.T) {
	archive := "tomoshibi-20261130-033000Z-scheduled.tar.gz"
	for _, tc := range []struct {
		name, stored string
		want         []string
	}{
		{"relative", `"mybackups"`, []string{"backups", "mybackups"}},
		{"nested", `"archive/tomoshibi"`, []string{"backups", "archive"}},
		{"outside", `"../elsewhere"`, []string{"backups"}},
		{"reserved", `"imports/x"`, []string{"backups"}},
		{"default", `""`, []string{"backups"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := carryData(t, tc.stored, map[string]string{"backups/" + archive: "default", "mybackups/" + archive: "custom",
				"archive/tomoshibi/" + archive: "nested", "imports/x/" + archive: "reserved", "NOTES.txt": "notes"})
			res, err := forceRestore(t, data, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(res.Carried, tc.want) {
				t.Fatalf("carried %v, want %v", res.Carried, tc.want)
			}
			if _, err := os.Stat(filepath.Join(res.Previous, "NOTES.txt")); err != nil {
				t.Errorf("NOTES.txt: %v", err)
			}
		})
	}
}

// TestRestoreCarriesPinnedBackupDir: a backup.dir pinned in tomoshibi.toml
// or the environment (RestoreOptions.BackupDir) wins over the stored one;
// an absolute path within the data directory counts as well.
func TestRestoreCarriesPinnedBackupDir(t *testing.T) {
	archive := "tomoshibi-20261130-033000Z-scheduled.tar.gz"
	data := carryData(t, `"mybackups"`, map[string]string{"mybackups/" + archive: "stored", "nas/" + archive: "pinned"})
	pinned := filepath.Join(data, "nas")
	res, err := forceRestore(t, data, &pinned)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Carried, []string{"nas"}) {
		t.Fatalf("carried %v", res.Carried)
	}
	if b, err := os.ReadFile(filepath.Join(data, "nas", archive)); err != nil || string(b) != "pinned" {
		t.Fatalf("pinned archive: %q, %v", b, err)
	}
}
