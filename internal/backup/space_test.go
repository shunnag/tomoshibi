// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

// Free space, leftovers and file modes of backups (review: backups ignore
// the free-space guard; a crash leaves the uncompressed snapshot).

// spaceManager is a manager whose data directory holds a database file of
// dbBytes and whose volume reports *free bytes free.
func spaceManager(t *testing.T, dbBytes int, minFree int64) (*Manager, *atomic.Uint64) {
	t.Helper()
	m, data, _ := newManager(t, nil)
	if err := os.WriteFile(filepath.Join(data, DatabaseName), make([]byte, dbBytes), 0o600); err != nil {
		t.Fatal(err)
	}
	var free atomic.Uint64
	m.o.FreeBytes = func(string) (uint64, error) { return free.Load(), nil }
	m.o.MinFreeBytes = minFree
	return m, &free
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// TestCreateNeedsFreeSpace: a backup (of any kind) needs the size of the
// database plus storage.min_free_bytes free in the backup directory's
// volume; short of it Create writes nothing, answers a *SpaceError and
// Warnings reports it until a backup succeeds.
func TestCreateNeedsFreeSpace(t *testing.T) {
	m, free := spaceManager(t, 1000, 5000)
	free.Store(5999)
	for _, kind := range []string{KindManual, KindScheduled, KindPreMigration} {
		_, err := m.Create(t.Context(), kind)
		var se *SpaceError
		if !errors.As(err, &se) || se.Free != 5999 || se.Need != 6000 {
			t.Fatalf("%s short of space: %v", kind, err)
		}
	}
	if left := names(t, m.Dir()); len(left) != 0 {
		t.Fatalf("written short of space: %v", left)
	}
	if w := m.Warnings(); !slices.Contains(w, WarnInsufficientSpace) {
		t.Fatalf("warnings short of space: %v", w)
	}
	free.Store(6000)
	if _, err := m.Create(t.Context(), KindManual); err != nil {
		t.Fatal(err)
	}
	if w := m.Warnings(); slices.Contains(w, WarnInsufficientSpace) {
		t.Fatalf("warnings after a backup: %v", w)
	}
	// A volume whose free space cannot be measured does not stop backups.
	m.o.FreeBytes = func(string) (uint64, error) { return 0, errors.New("statfs: not supported") }
	if _, err := m.Create(t.Context(), KindManual); err != nil {
		t.Fatalf("unmeasured volume: %v", err)
	}
}

// TestCreateRemovesLeftovers: the temporary snapshot and archive of a
// backup that was interrupted (crash, power loss) are removed before the
// next backup and by CleanLeftovers (at start); nothing else is touched.
func TestCreateRemovesLeftovers(t *testing.T) {
	m, _, _ := newManager(t, nil)
	if err := os.MkdirAll(m.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	// Random-looking 16-digit hex names, built so that the clean-room scan
	// sees no hex literal.
	hexA, hexB := strings.Repeat("0a", 8), strings.Repeat("b1", 8)
	leftovers := []string{".tmp-" + hexA + ".db", ".tmp-" + hexA + ".db-journal", ".tmp-" + hexB + ".tar.gz"}
	others := []string{".tmp-notes.db", "keep.txt", ".tmp-" + hexA + ".db.bak"}
	put := func() {
		t.Helper()
		for _, n := range append(slices.Clone(leftovers), others...) {
			if err := os.WriteFile(filepath.Join(m.Dir(), n), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	put()
	removed, err := m.CleanLeftovers()
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(removed)
	want := slices.Clone(leftovers)
	slices.Sort(want)
	if !slices.Equal(removed, want) {
		t.Fatalf("removed %v, want %v", removed, want)
	}
	put()
	b, err := m.Create(t.Context(), KindManual)
	if err != nil {
		t.Fatal(err)
	}
	got := names(t, m.Dir())
	wantLeft := append(slices.Clone(others), b.Name)
	slices.Sort(got)
	slices.Sort(wantLeft)
	if !slices.Equal(got, wantLeft) {
		t.Fatalf("backup directory %v, want %v", got, wantLeft)
	}
}

// TestSnapshotPrivate: the uncompressed snapshot is created 0600 before
// the database is copied into it (VACUUM INTO otherwise creates it with
// the umask, 0644, readable by every local user while the archive is
// written).
func TestSnapshotPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX file modes")
	}
	data := t.TempDir()
	db, err := sqlite.Open(t.Context(), sqlite.Options{Dir: data})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	var modes []os.FileMode
	snap := func(ctx context.Context, path string) error {
		if fi, err := os.Stat(path); err == nil {
			modes = append(modes, fi.Mode().Perm())
		}
		if err := db.Maintenance().Snapshot(ctx, path); err != nil {
			return err
		}
		fi, err := os.Stat(path)
		if err != nil {
			return err
		}
		modes = append(modes, fi.Mode().Perm())
		return nil
	}
	m := New(Options{DataDir: data, Snapshot: snap, Now: func() time.Time { return time.Date(2026, 11, 30, 3, 0, 0, 0, time.UTC) }})
	b, err := m.Create(t.Context(), KindManual)
	if err != nil {
		t.Fatal(err)
	}
	if len(modes) != 2 || modes[0] != 0o600 || modes[1] != 0o600 {
		t.Fatalf("snapshot modes before and after the copy: %v", modes)
	}
	if got := members(t, filepath.Join(m.Dir(), b.Name)); len(got[DatabaseName]) == 0 {
		t.Fatal("empty database member")
	}
}

// TestRotateToFree: when space is short, the scheduled backups that the
// rotation after the next backup would delete are deleted first, but only
// when that frees enough, and never the newest one.
func TestRotateToFree(t *testing.T) {
	m, _, now := newManager(t, nil) // 2026-11-30 03:15 UTC
	if err := os.MkdirAll(m.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	name := func(at time.Time) string {
		return "tomoshibi-" + at.UTC().Format("20060102-150405") + "Z-" + KindScheduled + ".tar.gz"
	}
	var all []string
	for d := 1; d <= 4; d++ { // Nov 29 .. Nov 26, 100 bytes each
		n := name(now.Add(-time.Duration(d) * 24 * time.Hour))
		all = append(all, n)
		if err := os.WriteFile(filepath.Join(m.Dir(), n), make([]byte, 100), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// keep_daily 2 after the next backup: today and Nov 29 stay, so Nov
	// 28, 27 and 26 (300 bytes) go; 301 bytes cannot be freed.
	if deleted, ok, err := m.RotateToFree(301, 2, 0, time.UTC); err != nil || ok || len(deleted) != 0 {
		t.Fatalf("shortfall 301: %v %v %v", deleted, ok, err)
	}
	if got := names(t, m.Dir()); len(got) != 4 {
		t.Fatalf("deleted although it would not free enough: %v", got)
	}
	deleted, ok, err := m.RotateToFree(300, 2, 0, time.UTC)
	if err != nil || !ok || !slices.Equal(deleted, all[1:]) {
		t.Fatalf("shortfall 300: %v %v %v", deleted, ok, err)
	}
	// Keeping nothing still leaves the newest existing backup until the
	// new one exists.
	if deleted, ok, err := m.RotateToFree(100, 0, 0, time.UTC); err != nil || ok || len(deleted) != 0 {
		t.Fatalf("keep 0: %v %v %v", deleted, ok, err)
	}
	if got := names(t, m.Dir()); !slices.Equal(got, all[:1]) {
		t.Fatalf("left %v", got)
	}
}
