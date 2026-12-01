// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

func TestBackupRestoreCLI(t *testing.T) {
	src := t.TempDir()
	withStore(t, src, func(*sqlite.DB) {})
	data := filepath.Join(t.TempDir(), "restored")
	args := []string{"backup", "restore", "--from", src, "--data", data}
	out := mustCLI(t, "", args...)
	for _, want := range []string{data, "--data", "起動", "Start Tomoshibi"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q: %q", want, out)
		}
	}
	failCLI(t, 1, "", args, "--force")
	mustCLI(t, "", append(args, "--force")...)
	for _, args := range [][]string{
		{"backup"}, {"backup", "restore", "--from", src}, {"backup", "restore", "--data", data},
		{"backup", "restore", "--from", src, "--data", data, "extra"},
	} {
		failCLI(t, 2, "", args, "usage:")
	}
}

// --- last-data: restore guards ---

// tree lists the relative paths below dir.
func tree(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if rel, _ := filepath.Rel(dir, path); rel != "." {
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestBackupRestoreForceForeignDir: --force replaces only a Tomoshibi data
// directory (one with tomoshibi.db): any other populated directory (a
// typo such as --data /var/lib) is refused, named with what it holds, and
// left as it was (review: restore --force exchanged any directory).
func TestBackupRestoreForceForeignDir(t *testing.T) {
	src := t.TempDir()
	withStore(t, src, func(*sqlite.DB) {})
	parent := t.TempDir()
	foreign := filepath.Join(parent, "home")
	if err := os.MkdirAll(filepath.Join(foreign, "Documents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(foreign, "Documents", "thesis.txt"), []byte("chapter 1"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := tree(t, foreign)
	failCLI(t, 1, "", []string{"backup", "restore", "--from", src, "--data", foreign, "--force"},
		"Tomoshibi のデータディレクトリではありません", "not a Tomoshibi data directory", "Documents")
	if got := tree(t, foreign); strings.Join(got, " ") != strings.Join(before, " ") {
		t.Fatalf("foreign directory changed: %v, was %v", got, before)
	}
	if entries, _ := os.ReadDir(parent); len(entries) != 1 {
		t.Fatalf("left beside it: %v", entries)
	}
}

// TestBackupRestoreChecksDestinationFirst: the destination is checked
// (server lock, emptiness) before the backup is read: against a running
// server the answer is "in use" even for an archive that cannot be read,
// and nothing is unpacked beside it.
func TestBackupRestoreChecksDestinationFirst(t *testing.T) {
	parent := t.TempDir()
	live := filepath.Join(parent, "data")
	db, err := sqlite.Open(t.Context(), sqlite.Options{Dir: live})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	bad := filepath.Join(t.TempDir(), "damaged.tar.gz")
	if err := os.WriteFile(bad, []byte("not a backup"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, force := range []bool{false, true} {
		args := []string{"backup", "restore", "--from", bad, "--data", live}
		if force {
			args = append(args, "--force")
		}
		failCLI(t, 1, "", args, "使用中", "is in use")
	}
	other := filepath.Join(parent, "other")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "notes.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	failCLI(t, 1, "", []string{"backup", "restore", "--from", bad, "--data", other}, "空ではありません", "not empty", "--force")
	if entries, _ := os.ReadDir(parent); len(entries) != 2 {
		t.Fatalf("staged beside the destination: %v", entries)
	}
}

// TestBackupRestoreForceCarriesState: --force keeps the backups, the ACME
// and self-signed certificates and tomoshibi.toml (when the backup has
// none) in the restored directory and says so; the previous folder keeps
// the rest (review: the documented cleanup deleted every backup).
func TestBackupRestoreForceCarriesState(t *testing.T) {
	src := t.TempDir()
	withStore(t, src, func(*sqlite.DB) {})
	data := filepath.Join(t.TempDir(), "data")
	withStore(t, data, func(*sqlite.DB) {})
	for name, content := range map[string]string{
		"backups/tomoshibi-20261130-033000Z-scheduled.tar.gz": "archive",
		"acme/account.json": "account", "tls/cert.pem": "cert", "tomoshibi.toml": "# kept\n",
	} {
		p := filepath.Join(data, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out := mustCLI(t, "", "backup", "restore", "--from", src, "--data", data, "--force")
	for _, name := range []string{"backups", "acme", "tls", "tomoshibi.toml"} {
		if !strings.Contains(out, "Moved from the previous data: "+filepath.Join(data, name)) {
			t.Errorf("output does not name %s:\n%s", name, out)
		}
	}
	for name, want := range map[string]string{
		"backups/tomoshibi-20261130-033000Z-scheduled.tar.gz": "archive",
		"acme/account.json": "account", "tls/cert.pem": "cert", "tomoshibi.toml": "# kept\n",
	} {
		if b, err := os.ReadFile(filepath.Join(data, filepath.FromSlash(name))); err != nil || string(b) != want {
			t.Errorf("restored directory: %s = %q, %v", name, b, err)
		}
	}
	if !strings.Contains(out, "Destination: "+data) || !strings.Contains(out, "Previous data: ") {
		t.Errorf("output:\n%s", out)
	}
}

// TestBackupRestoreSecretsKeyHelp: a backup with sealed settings but no
// secrets.key is refused with what to do next, in both languages.
func TestBackupRestoreSecretsKeyHelp(t *testing.T) {
	src := t.TempDir()
	withStore(t, src, func(db *sqlite.DB) {
		if err := db.Settings().Set(t.Context(), "smtp.password", `"sealed:v1:AAAA"`, 0, time.Now()); err != nil {
			t.Fatal(err)
		}
	})
	if err := os.Remove(filepath.Join(src, "secrets.key")); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(t.TempDir(), "data")
	failCLI(t, 1, "", []string{"backup", "restore", "--from", src, "--data", data},
		"secrets.key が必要", "tomoshibi.db と同じフォルダー", "requires secrets.key", "next to tomoshibi.db")
}

// TestBackupRestoreBoundsMembers: a member beyond its bound (here a
// tomoshibi.toml over 1 MiB) is refused before it is written, with the
// reason in both languages, and nothing is created.
func TestBackupRestoreBoundsMembers(t *testing.T) {
	src := t.TempDir()
	withStore(t, src, func(*sqlite.DB) {})
	if err := os.WriteFile(filepath.Join(src, "tomoshibi.toml"), make([]byte, 1<<20+1), 0o600); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(t.TempDir(), "data")
	failCLI(t, 1, "", []string{"backup", "restore", "--from", src, "--data", data}, "tomoshibi.toml", "受け付けられません", "is refused")
	if entries, _ := os.ReadDir(filepath.Dir(data)); len(entries) != 0 {
		t.Fatalf("created: %v", entries)
	}
}

// --- end last-data ---
