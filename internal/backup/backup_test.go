// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"testing"
	"time"
)

func newManager(t *testing.T, snap func(ctx context.Context, path string) error) (*Manager, string, *time.Time) {
	t.Helper()
	data := t.TempDir()
	now := time.Date(2026, 11, 30, 3, 15, 0, 0, time.UTC)
	if snap == nil {
		snap = func(_ context.Context, path string) error {
			return os.WriteFile(path, []byte("SQLite snapshot"), 0o600)
		}
	}
	m := New(Options{DataDir: data, Snapshot: snap, Now: func() time.Time { return now }})
	return m, data, &now
}

func members(t *testing.T, path string) map[string]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	out := map[string]string{}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(tr)
		out[h.Name] = string(b)
		if h.Mode != 0o600 {
			t.Errorf("%s mode %o", h.Name, h.Mode)
		}
	}
}

func TestCreateListOpenDelete(t *testing.T) {
	m, data, _ := newManager(t, nil)
	if err := os.WriteFile(filepath.Join(data, SecretsName), []byte("secret bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := m.List()
	if err != nil || len(list) != 0 {
		t.Fatalf("empty list = %v, %v", list, err)
	}
	if _, ok := m.Last(); ok {
		t.Fatal("Last without backups")
	}
	a, err := m.Create(t.Context(), KindManual)
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "tomoshibi-20261130-031500Z-manual.tar.gz" || a.Bytes <= 0 || a.Kind != KindManual {
		t.Fatalf("created %+v", a)
	}
	// Same second (fake clock): a second backup gets a free name.
	b, err := m.Create(t.Context(), KindManual)
	if err != nil || b.Name != "tomoshibi-20261130-031500Z-2-manual.tar.gz" {
		t.Fatalf("second %+v %v", b, err)
	}
	fi, err := os.Stat(m.Dir())
	if err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o700) {
		t.Fatalf("backup dir %v %v", fi, err)
	}
	path := filepath.Join(m.Dir(), a.Name)
	if fi, err := os.Stat(path); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("archive %v %v", fi, err)
	}
	got := members(t, path)
	if got[DatabaseName] != "SQLite snapshot" || got[SecretsName] != "secret bytes" {
		t.Fatalf("members %v", got)
	}
	if _, ok := got[ConfigName]; ok {
		t.Fatal("a missing tomoshibi.toml was archived")
	}
	list, err = m.List()
	if err != nil || len(list) != 2 {
		t.Fatalf("list %v %v", list, err)
	}
	names := []string{list[0].Name, list[1].Name}
	if !sort.StringsAreSorted([]string{names[1], names[0]}) {
		t.Fatalf("order %v", names)
	}
	f, info, err := m.Open(a.Name)
	if err != nil || info.Bytes != a.Bytes {
		t.Fatalf("Open %+v %v", info, err)
	}
	_ = f.Close()
	if err := m.Delete(a.Name); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete(a.Name); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second Delete %v", err)
	}
	if _, _, err := m.Open(a.Name); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Open deleted %v", err)
	}
	entries, _ := os.ReadDir(m.Dir())
	for _, e := range entries {
		if e.Name() != b.Name {
			t.Errorf("left over in the backup directory: %s", e.Name())
		}
	}
}

// TestNames: only names written by Create are listed, opened or deleted.
func TestNames(t *testing.T) {
	m, data, _ := newManager(t, nil)
	if err := os.MkdirAll(m.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "tomoshibi.db"), []byte("live"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.Dir(), "notes.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"..", "../tomoshibi.db", "notes.txt", "tomoshibi-20261130-031500Z-manual.tar.gz/..",
		"tomoshibi-20261130-031500Z-other.tar.gz", "", "/etc/passwd"} {
		if ValidName(name) {
			t.Errorf("ValidName(%q)", name)
		}
		if _, _, err := m.Open(name); !errors.Is(err, ErrNotFound) {
			t.Errorf("Open(%q) = %v", name, err)
		}
		if err := m.Delete(name); !errors.Is(err, ErrNotFound) {
			t.Errorf("Delete(%q) = %v", name, err)
		}
	}
	if list, _ := m.List(); len(list) != 0 {
		t.Fatalf("listed %v", list)
	}
	if _, err := os.Stat(filepath.Join(m.Dir(), "notes.txt")); err != nil {
		t.Fatal("a foreign file was removed")
	}
}

func TestBusyAndFailure(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	m, _, _ := newManager(t, func(_ context.Context, path string) error {
		close(started)
		<-release
		return os.WriteFile(path, []byte("db"), 0o600)
	})
	done := make(chan error)
	go func() {
		_, err := m.Create(context.Background(), KindManual)
		done <- err
	}()
	<-started
	if _, err := m.Create(t.Context(), KindManual); !errors.Is(err, ErrBusy) {
		t.Fatalf("concurrent Create = %v", err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	m2, _, _ := newManager(t, func(context.Context, string) error { return errors.New("disk full") })
	if _, err := m2.Create(t.Context(), KindManual); err == nil {
		t.Fatal("Create succeeded without a snapshot")
	}
	entries, _ := os.ReadDir(m2.Dir())
	if len(entries) != 0 {
		t.Fatalf("left over after a failure: %v", entries)
	}
	if _, err := m2.Create(t.Context(), "weekly"); err == nil {
		t.Fatal("unknown kind accepted")
	}
}

func TestDirSetting(t *testing.T) {
	data := t.TempDir()
	dir := ""
	m := New(Options{DataDir: data, Dir: func() string { return dir }})
	if m.Dir() != filepath.Join(data, "backups") {
		t.Fatal(m.Dir())
	}
	dir = "snaps"
	if m.Dir() != filepath.Join(data, "snaps") {
		t.Fatal(m.Dir())
	}
	abs := t.TempDir()
	dir = abs
	if m.Dir() != abs {
		t.Fatal(m.Dir())
	}
}
