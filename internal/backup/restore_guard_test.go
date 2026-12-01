// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// Guards of the restore (review: restore --force replaces any directory,
// unpacks before checking the destination, writes members of any size,
// leaves the backups in the previous folder).

// archiveOf writes a .tar.gz with the given members (name -> content).
func archiveOf(t *testing.T, members map[string][]byte) string {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, name := range []string{DatabaseName, ConfigName, SecretsName} {
		b, ok := members[name]
		if !ok {
			continue
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(b)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tw.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "backup.tar.gz")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestRestoreBoundsMembers: secrets.key must be 32 bytes, tomoshibi.toml
// at most 1 MiB and the database must fit the free space beside the data
// directory less a reserve; a member beyond its bound is refused from its
// header, before it is written, and nothing is left behind.
func TestRestoreBoundsMembers(t *testing.T) {
	_, archive := restoreFixture(t)
	db := func() []byte {
		t.Helper()
		gz, err := os.Open(archive)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = gz.Close() }()
		zr, err := gzip.NewReader(gz)
		if err != nil {
			t.Fatal(err)
		}
		tr := tar.NewReader(zr)
		for {
			h, err := tr.Next()
			if err != nil {
				t.Fatal(err)
			}
			if h.Name == DatabaseName {
				var b bytes.Buffer
				if _, err := b.ReadFrom(tr); err != nil {
					t.Fatal(err)
				}
				return b.Bytes()
			}
		}
	}()
	key := bytes.Repeat([]byte{7}, 32)
	for _, tc := range []struct {
		name    string
		members map[string][]byte
		free    uint64
		member  string
	}{
		{"long key", map[string][]byte{DatabaseName: db, SecretsName: make([]byte, 33)}, 1 << 40, SecretsName},
		{"short key", map[string][]byte{DatabaseName: db, SecretsName: make([]byte, 31)}, 1 << 40, SecretsName},
		{"large toml", map[string][]byte{DatabaseName: db, SecretsName: key, ConfigName: make([]byte, 1<<20+1)}, 1 << 40, ConfigName},
		{"database beyond the free space", map[string][]byte{DatabaseName: append(slices.Clone(db), make([]byte, 2<<20)...), SecretsName: key},
			restoreReserve + 1<<20, DatabaseName},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent := t.TempDir()
			data := filepath.Join(parent, "data")
			_, err := Restore(t.Context(), RestoreOptions{From: archiveOf(t, tc.members), Data: data,
				FreeBytes: func(string) (uint64, error) { return tc.free, nil }})
			var me *MemberError
			if !errors.As(err, &me) || me.Name != tc.member {
				t.Fatalf("restore: %v, want a refused %s", err, tc.member)
			}
			if entries, _ := os.ReadDir(parent); len(entries) != 0 {
				t.Fatalf("left behind: %v", entries)
			}
		})
	}
	// Within the bounds the same database restores.
	data := filepath.Join(t.TempDir(), "data")
	if _, err := Restore(t.Context(), RestoreOptions{From: archiveOf(t, map[string][]byte{DatabaseName: db, SecretsName: key}),
		Data: data, FreeBytes: func(string) (uint64, error) { return restoreReserve + uint64(len(db)), nil }}); err != nil {
		t.Fatal(err)
	}
}

// TestRestoreForceKeepsState: over a Tomoshibi data directory, --force
// moves backups/, acme/, tls/ and tomoshibi.toml into the restored
// directory when the backup has none of its own (an archive with
// tomoshibi.toml keeps its own; the previous one stays in the previous
// folder), and reports what it moved. A directory without tomoshibi.db is
// refused and left untouched.
func TestRestoreForceKeepsState(t *testing.T) {
	data, archive := restoreFixture(t) // data: tomoshibi.db, secrets.key, tomoshibi.toml, backups/
	for name, content := range map[string]string{"acme/account.json": "account", "tls/cert.pem": "cert"} {
		p := filepath.Join(data, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(data, ConfigName), []byte("# previous\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := Restore(t.Context(), RestoreOptions{From: archive, Data: data, Force: true}) // archive has a toml
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(res.Previous) })
	if !slices.Equal(res.Carried, []string{"backups", "acme", "tls"}) {
		t.Fatalf("carried %v", res.Carried)
	}
	if got := string(readFile(t, filepath.Join(data, ConfigName))); got != "# test configuration\n" {
		t.Fatalf("restored tomoshibi.toml %q", got)
	}
	if got := string(readFile(t, filepath.Join(res.Previous, ConfigName))); got != "# previous\n" {
		t.Fatalf("previous tomoshibi.toml %q", got)
	}
	for _, name := range []string{"acme/account.json", "tls/cert.pem", filepath.Join("backups", filepath.Base(archive))} {
		if _, err := os.Stat(filepath.Join(data, filepath.FromSlash(name))); err != nil {
			t.Errorf("not carried: %s: %v", name, err)
		}
	}

	// Without tomoshibi.toml in the backup, the previous one is kept too.
	src := t.TempDir()
	for _, name := range []string{DatabaseName, SecretsName} {
		if err := os.WriteFile(filepath.Join(src, name), readFile(t, filepath.Join(data, name)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	res2, err := Restore(t.Context(), RestoreOptions{From: src, Data: data, Force: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(res2.Previous) })
	if !slices.Equal(res2.Carried, []string{"backups", "acme", "tls", ConfigName}) {
		t.Fatalf("carried without a toml %v", res2.Carried)
	}
	if got := string(readFile(t, filepath.Join(data, ConfigName))); got != "# test configuration\n" {
		t.Fatalf("carried tomoshibi.toml %q", got)
	}

	// A directory without tomoshibi.db is not replaced.
	foreign := filepath.Join(t.TempDir(), "var-lib")
	if err := os.MkdirAll(filepath.Join(foreign, "postgresql"), 0o700); err != nil {
		t.Fatal(err)
	}
	_, err = Restore(t.Context(), RestoreOptions{From: archive, Data: foreign, Force: true})
	var fe *ForeignDirError
	if !errors.As(err, &fe) || !slices.Equal(fe.Found, []string{"postgresql"}) {
		t.Fatalf("foreign directory: %v", err)
	}
	if entries, _ := os.ReadDir(foreign); len(entries) != 1 {
		t.Fatalf("foreign directory changed: %v", entries)
	}
	if entries, _ := os.ReadDir(filepath.Dir(foreign)); len(entries) != 1 {
		t.Fatalf("left beside the foreign directory: %v", entries)
	}
}
