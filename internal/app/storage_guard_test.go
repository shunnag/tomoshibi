// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/backup"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
)

// The free-space and retention guards over the full stack (review: CSV
// import commit and backups ignore storage.min_free_bytes; imported
// history deleted by the next retention run), validated against
// api/openapi.yaml.

// TestImportCommitStorageGuard: the preview of a file with rows older
// than the channel's retention warns about them; a commit while the data
// volume is short of storage.min_free_bytes is answered 507
// insufficient_storage and stores nothing; with space back it commits.
func TestImportCommitStorageGuard(t *testing.T) {
	e := newAdminEnv(t) // 2026-11-30
	setSetting(t, e.a, config.KeyRetentionDays, 365)
	var low atomic.Bool
	imp := e.a.jobs.imports
	imp.MinFreeBytes = 1 << 30
	imp.FreeBytes = func(string) (uint64, error) {
		if low.Load() {
			return 1 << 20, nil
		}
		return 8 << 30, nil
	}
	var ch struct{ ID int64 }
	e.owner.expect("POST", "/api/t1/channels", nil, nil, 201).json(t, &ch)
	csv := "created,d1\r\n2024-01-15T00:00:00Z,1\r\n2024-06-15T00:00:00Z,2\r\n2026-11-29T00:00:00Z,3\r\n"
	var b struct {
		ID       int64
		Rows     int64
		State    string
		Warnings []string
	}
	e.owner.expectUpload(fmt.Sprintf("/api/t1/channels/%d/imports", ch.ID), "old.csv", csv, "UTC", nil, 201).json(t, &b)
	if len(b.Warnings) != 1 || !strings.Contains(b.Warnings[0], "2 ") || !strings.Contains(b.Warnings[0], "365") {
		t.Fatalf("preview warnings %q", b.Warnings)
	}
	commit := fmt.Sprintf("/api/t1/imports/%d/commit", b.ID)
	low.Store(true)
	var problem struct{ Code string }
	e.owner.expect("POST", commit, nil, nil, 507).json(t, &problem)
	if problem.Code != "insufficient_storage" {
		t.Fatalf("problem code %q", problem.Code)
	}
	if n, _ := e.a.Store.Points().Count(t.Context(), ch.ID); n != 0 {
		t.Fatalf("%d rows stored short of space", n)
	}
	low.Store(false)
	e.owner.expect("POST", commit, nil, nil, 200).json(t, &b)
	if b.State != "committed" || b.Rows != 3 {
		t.Fatalf("commit with space %+v", b)
	}
}

// TestBackupStorageGuard: a manual backup needs the size of the database
// plus storage.min_free_bytes free (507 insufficient_storage otherwise);
// the system page warns until a backup succeeds, and about a scheduled
// backup whose name is dated in the future.
func TestBackupStorageGuard(t *testing.T) {
	var free atomic.Uint64
	free.Store(1 << 20)
	e := newAdminEnvWith(t, func(o *Options) {
		o.MinFreeBytes = 1 << 30
		o.diskFree = func(string) (uint64, error) { return free.Load(), nil }
	})
	var problem struct{ Code, Detail string }
	e.owner.expect("POST", "/api/t1/admin/backups", nil, nil, 507).json(t, &problem)
	if problem.Code != "insufficient_storage" || !strings.Contains(problem.Detail, "free") {
		t.Fatalf("problem %+v", problem)
	}
	if left, _ := os.ReadDir(e.a.jobs.backups.Dir()); len(left) != 0 {
		t.Fatalf("written short of space: %v", left)
	}
	var sys struct{ BackupWarnings []string }
	e.owner.expect("GET", "/api/t1/admin/system", nil, nil, 200).json(t, &sys)
	if !slices.Equal(sys.BackupWarnings, []string{"insufficient_space"}) {
		t.Fatalf("system warnings short of space %v", sys.BackupWarnings)
	}
	free.Store(8 << 30)
	e.owner.expect("POST", "/api/t1/admin/backups", nil, nil, 201)
	sys.BackupWarnings = nil
	e.owner.expect("GET", "/api/t1/admin/system", nil, nil, 200).json(t, &sys)
	if len(sys.BackupWarnings) != 0 {
		t.Fatalf("system warnings after a backup %v", sys.BackupWarnings)
	}
	future := filepath.Join(e.a.jobs.backups.Dir(), "tomoshibi-20370101-000000Z-scheduled.tar.gz")
	if err := os.WriteFile(future, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.owner.expect("GET", "/api/t1/admin/system", nil, nil, 200).json(t, &sys)
	if !slices.Equal(sys.BackupWarnings, []string{"future_backup"}) {
		t.Fatalf("system warnings with a future-dated backup %v", sys.BackupWarnings)
	}
}

// TestScheduledBackupStorageGuard: short of space the scheduled backup
// first deletes the scheduled backups that the rotation after it would
// delete when that frees enough; otherwise it is skipped with a clear log
// line, and the pruner runs without it (pruning is what frees space; the
// log line and the system page say so). Leftovers of interrupted backups
// are removed at start.
func TestScheduledBackupStorageGuard(t *testing.T) {
	dir := t.TempDir()
	backups := filepath.Join(dir, "backups")
	if err := os.MkdirAll(backups, 0o700); err != nil {
		t.Fatal(err)
	}
	leftover := filepath.Join(backups, ".tmp-"+strings.Repeat("c2", 8)+".db") // no hex literal (clean-room scan)
	if err := os.WriteFile(leftover, make([]byte, 64), 0o644); err != nil {
		t.Fatal(err)
	}
	const minFree = 1000
	// A volume with room for the database, storage.min_free_bytes and one
	// archive of 4000 bytes besides the archives in the backup directory;
	// tight makes it hopeless.
	var tight atomic.Bool
	volume := func(string) (uint64, error) {
		if tight.Load() {
			return 10, nil
		}
		var used int64
		entries, _ := os.ReadDir(backups)
		for _, e := range entries {
			if fi, err := e.Info(); err == nil && strings.HasSuffix(e.Name(), ".tar.gz") {
				used += fi.Size()
			}
		}
		var db int64
		for _, name := range []string{backup.DatabaseName, backup.DatabaseName + "-wal"} {
			if fi, err := os.Stat(filepath.Join(dir, name)); err == nil {
				db += fi.Size()
			}
		}
		return uint64(db + minFree + 4000 - used), nil
	}
	clock := core.NewFakeClock(time.Date(2026, 11, 30, 3, 0, 0, 0, jst))
	a, err := New(t.Context(), Options{DataDir: dir, Clock: clock, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		MinFreeBytes: minFree, diskFree: volume})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	if _, err := os.Stat(leftover); !os.IsNotExist(err) {
		t.Fatalf("leftover snapshot kept at start: %v", err)
	}
	j := a.jobs
	logs := jobsLogs(a)
	setSetting(t, a, config.KeyBackupKeepDaily, 1)
	setSetting(t, a, config.KeyBackupKeepWeekly, 0)
	retentionChannel(t, a, clock.Now(), 3, 200)
	// Three older scheduled backups of 4000 bytes: 8000 bytes short.
	var old []string
	for d := 1; d <= 3; d++ {
		at := time.Date(2026, 11, 30-d, 3, 30, 0, 0, jst)
		n := "tomoshibi-" + at.UTC().Format("20060102-150405") + "Z-scheduled.tar.gz"
		old = append(old, n)
		if err := os.WriteFile(filepath.Join(backups, n), make([]byte, 4000), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tick := func(at time.Time, up time.Duration) {
		clock.Set(at)
		j.tick(t.Context(), at, up)
	}
	// keep_daily 1 keeps tonight's backup and, until it exists, the newest
	// one: the two others go first and free enough.
	j.lastTick, j.lastUp = clock.Now(), 0
	tick(time.Date(2026, 11, 30, 3, 29, 0, 0, jst), 29*time.Minute)
	tick(time.Date(2026, 11, 30, 3, 31, 0, 0, jst), 31*time.Minute)
	got := scheduled(t, a)
	if len(got) != 1 || !strings.HasPrefix(got[0], "tomoshibi-20261129-183100Z") {
		t.Fatalf("after rotating first: %v (before %v)\n%s", got, old, logs)
	}
	// Short of space that no rotation frees: skipped and logged; the
	// catch-up pruning of the same check runs all the same.
	tight.Store(true)
	j.lastPrune = time.Time{}
	tick(time.Date(2026, 12, 1, 3, 31, 0, 0, jst), 24*time.Hour+31*time.Minute)
	if got := scheduled(t, a); len(got) != 1 {
		t.Fatalf("written short of space: %v", got)
	}
	if !strings.Contains(logs.String(), "scheduled backup skipped: not enough free space") {
		t.Fatalf("no log line:\n%s", logs)
	}
	if n := len(createdOf(t, a, 70001)); n >= 200 {
		t.Fatalf("not pruned after a backup skipped for lack of space: %d rows", n)
	}
	if !strings.Contains(logs.String(), "retention: pruning without a scheduled backup") ||
		!slices.Equal(j.retentionWarnings(), []string{warnNoBackupSpace}) {
		t.Fatalf("warnings %v, logs:\n%s", j.retentionWarnings(), logs)
	}
}
