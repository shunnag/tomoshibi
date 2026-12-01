// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"os"
	"path/filepath"
	"runtime"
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
	errOut := failCLI(t, 1, "", []string{"backup", "restore", "--from", src, "--data", foreign, "--force"},
		"Tomoshibi のデータディレクトリではありません", "not a Tomoshibi data directory", "Documents")
	if strings.Contains(errOut, "%!") {
		t.Errorf("malformed message:\n%s", errOut)
	}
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

// populate writes files (slash-separated paths relative to dir).
func populate(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// TestBackupRestoreForceCarriesEveryEntry: when one entry of the previous
// data cannot be moved (here acme, a folder without write permission), the
// others are still carried over, the output names what was moved and
// what was not, and says that the restore itself is complete, in both
// languages (review: the carry-over stopped at the first failure and
// left tls and tomoshibi.toml behind with only an error line).
func TestBackupRestoreForceCarriesEveryEntry(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder that the user cannot move (POSIX permissions, not root)")
	}
	src := t.TempDir()
	withStore(t, src, func(*sqlite.DB) {})
	data := filepath.Join(t.TempDir(), "data")
	withStore(t, data, func(*sqlite.DB) {})
	populate(t, data, map[string]string{
		"backups/tomoshibi-20261130-033000Z-scheduled.tar.gz": "archive",
		"acme/account.json": "account", "tls/cert.pem": "cert", "tomoshibi.toml": "# kept\n",
	})
	acme := filepath.Join(data, "acme")
	if err := os.Chmod(acme, 0o500); err != nil {
		t.Fatal(err)
	}
	var previous string
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(previous, "acme"), 0o700); _ = os.Chmod(acme, 0o700) })
	code, out, errOut := cli(t, "", "backup", "restore", "--from", src, "--data", data, "--force")
	if code != 1 {
		t.Fatalf("exit %d, want 1\nstdout: %s\nstderr: %s", code, out, errOut)
	}
	_, rest, _ := strings.Cut(out, "Previous data: ")
	previous, _, _ = strings.Cut(rest, "\n")
	for _, name := range []string{"backups", "tls", "tomoshibi.toml"} {
		if !strings.Contains(out, "Moved from the previous data: "+filepath.Join(data, name)) {
			t.Errorf("output does not name %s as moved:\n%s", name, out)
		}
	}
	for _, want := range []string{"Not moved from the previous data: " + filepath.Join(previous, "acme"), "permission denied", "移せなかったもの",
		"復元そのものは完了", "The restore itself is complete"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	for _, want := range []string{"復元は完了しました", "the restore is complete", "acme", previous, "by hand"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errOut)
		}
	}
	for name, want := range map[string]string{
		"backups/tomoshibi-20261130-033000Z-scheduled.tar.gz": "archive", "tls/cert.pem": "cert", "tomoshibi.toml": "# kept\n",
	} {
		if b, err := os.ReadFile(filepath.Join(data, filepath.FromSlash(name))); err != nil || string(b) != want {
			t.Errorf("restored directory: %s = %q, %v", name, b, err)
		}
	}
	if b, err := os.ReadFile(filepath.Join(previous, "acme", "account.json")); err != nil || string(b) != "account" {
		t.Errorf("acme left in the previous data: %q, %v", b, err)
	}
}

// TestBackupRestoreForceCarriesBackupDir: a backup.dir set through the
// admin settings (stored in the database, always within the data
// directory) or in the environment is carried over with its archives;
// other entries stay in the previous data (review: only the folder named
// backups was carried, and deleting the previous data deleted every
// archive of a custom backup.dir).
func TestBackupRestoreForceCarriesBackupDir(t *testing.T) {
	src := t.TempDir()
	withStore(t, src, func(*sqlite.DB) {})
	archive := "tomoshibi-20261130-033000Z-scheduled.tar.gz"
	t.Run("stored", func(t *testing.T) {
		data := filepath.Join(t.TempDir(), "data")
		withStore(t, data, func(db *sqlite.DB) {
			if err := db.Settings().Set(t.Context(), "backup.dir", `"mybackups"`, 0, time.Now()); err != nil {
				t.Fatal(err)
			}
		})
		populate(t, data, map[string]string{"backups/" + archive: "default", "mybackups/" + archive: "custom",
			"acme/account.json": "account", "tls/cert.pem": "cert", "tomoshibi.toml": "# kept\n", "NOTES.txt": "notes"})
		out := mustCLI(t, "", "backup", "restore", "--from", src, "--data", data, "--force")
		for _, name := range []string{"backups", "mybackups", "acme", "tls", "tomoshibi.toml"} {
			if !strings.Contains(out, "Moved from the previous data: "+filepath.Join(data, name)) {
				t.Errorf("output does not name %s:\n%s", name, out)
			}
		}
		if b, err := os.ReadFile(filepath.Join(data, "mybackups", archive)); err != nil || string(b) != "custom" {
			t.Errorf("the archive of backup.dir: %q, %v", b, err)
		}
		if _, err := os.Stat(filepath.Join(data, "NOTES.txt")); err == nil {
			t.Error("NOTES.txt carried over")
		}
	})
	t.Run("environment", func(t *testing.T) {
		data := filepath.Join(t.TempDir(), "data")
		withStore(t, data, func(*sqlite.DB) {})
		populate(t, data, map[string]string{"archive/nas/" + archive: "pinned"})
		old := environ
		environ = func() []string { return []string{"TOMOSHIBI_BACKUP_DIR=" + filepath.Join(data, "archive", "nas")} }
		t.Cleanup(func() { environ = old })
		out := mustCLI(t, "", "backup", "restore", "--from", src, "--data", data, "--force")
		if !strings.Contains(out, "Moved from the previous data: "+filepath.Join(data, "archive")) {
			t.Errorf("output does not name archive:\n%s", out)
		}
		if b, err := os.ReadFile(filepath.Join(data, "archive", "nas", archive)); err != nil || string(b) != "pinned" {
			t.Errorf("the archive of the pinned backup.dir: %q, %v", b, err)
		}
	})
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
