// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
)

// Scenarios of the final review of the retention pruner and the
// scheduled backups, on the job ticks: a clock that is ahead for longer
// than one check or across a restart, a host asleep at 04:00, and a
// scheduled backup that fails at 03:30.

// reviewApp opens the data directory dir on a fake clock at at; closing
// it more than once is harmless.
func reviewApp(t *testing.T, dir string, at time.Time) (*App, *core.FakeClock, func() error) {
	t.Helper()
	clock := core.NewFakeClock(at)
	a, err := New(t.Context(), Options{DataDir: dir, Clock: clock, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	closeApp := sync.OnceValue(a.Close)
	t.Cleanup(func() { _ = closeApp() })
	return a, clock, closeApp
}

// TestRetentionWrongClockAtStart: a server restarted with its clock ten
// years ahead does not prune in the catch-up after an hour, even after a
// device has posted under that clock (review: the catch-up deleted 200 of
// 201 rows of a channel with a retention of 365 days).
func TestRetentionWrongClockAtStart(t *testing.T) {
	dir := t.TempDir()
	start := time.Date(2026, 11, 30, 10, 0, 0, 0, jst)
	a, clock, closeApp := reviewApp(t, dir, start)
	setEnum(t, a, config.KeyBackupSchedule, "off")
	retentionChannel(t, a, start, 365, 200)
	for m := 1; m <= 30; m++ { // half an hour with the right clock
		at := start.Add(time.Duration(m) * time.Minute)
		clock.Set(at)
		a.jobs.tick(t.Context(), at, time.Duration(m)*time.Minute)
	}
	if err := closeApp(); err != nil {
		t.Fatal(err)
	}
	wrong := time.Date(2036, 1, 2, 0, 0, 0, 0, jst)
	b, clock, _ := reviewApp(t, dir, wrong)
	logs := jobsLogs(b)
	for m := 1; m <= 120; m++ {
		at := wrong.Add(time.Duration(m) * time.Minute)
		clock.Set(at)
		if m == 5 {
			pointAt(t, b, 70001, at, at) // a device posts under the wrong clock
		}
		b.jobs.tick(t.Context(), at, time.Duration(m)*time.Minute)
	}
	if n := len(createdOf(t, b, 70001)); n != 201 {
		t.Fatalf("two hours after a start with the clock in 2036: %d rows, want 201\n%s", n, logs)
	}
	if !strings.Contains(logs.String(), "retention: run held") {
		t.Fatalf("no warning:\n%s", logs)
	}
}

// TestRetentionClockJumpWhileRunning: a clock that jumps 400 days ahead
// while the server runs, and stays there while devices post every hour,
// does not prune at the next 04:00 of the wrong clock (review: the jump
// check covered only the check of the jump; the next night deleted all
// 200 old rows).
func TestRetentionClockJumpWhileRunning(t *testing.T) {
	start := time.Date(2026, 11, 30, 10, 0, 0, 0, jst)
	a, clock, _ := reviewApp(t, t.TempDir(), start)
	setEnum(t, a, config.KeyBackupSchedule, "off")
	retentionChannel(t, a, start, 365, 200)
	tick := func(at time.Time, up time.Duration) {
		clock.Set(at)
		a.jobs.tick(t.Context(), at, up)
	}
	for m := 10; m <= 60; m += 10 {
		tick(start.Add(time.Duration(m)*time.Minute), time.Duration(m)*time.Minute)
	}
	jump := start.Add(70*time.Minute + 400*24*time.Hour)
	posts := 0
	for i := 0; i <= 6*30; i++ { // 30 hours, a check every 10 minutes
		at := jump.Add(time.Duration(i) * 10 * time.Minute)
		if i%6 == 0 {
			pointAt(t, a, 70001, at, at)
			posts++
		}
		tick(at, 70*time.Minute+time.Duration(i)*10*time.Minute)
	}
	if n := len(createdOf(t, a, 70001)); n != 200+posts {
		t.Fatalf("30 hours after a jump of 400 days: %d rows, want %d", n, 200+posts)
	}
}

// TestRetentionAfterSuspend: a host that sleeps from 23:00 to 07:00 (the
// wall clock moves 8 hours, the monotonic clock a minute) prunes at the
// first consistent check after it wakes (review: the run of every night
// was skipped as a clock jump and never made up; after five nights 88
// rows older than the retention were left).
func TestRetentionAfterSuspend(t *testing.T) {
	start := time.Date(2026, 11, 30, 7, 0, 0, 0, jst)
	a, clock, _ := reviewApp(t, t.TempDir(), start)
	retentionChannel(t, a, start, 3, 0)
	up := time.Duration(0)
	var last time.Time
	for day := 0; day < 6; day++ {
		morning := start.AddDate(0, 0, day)
		if day > 0 {
			up += time.Minute // asleep since 23:00
		}
		for m := 0; m <= 16*60; m += 10 {
			at := morning.Add(time.Duration(m) * time.Minute)
			if m > 0 {
				up += 10 * time.Minute
			}
			if m%60 == 0 {
				pointAt(t, a, 70001, at, at)
			}
			clock.Set(at)
			a.jobs.tick(t.Context(), at, up)
			last = at
		}
	}
	// The run of the sixth morning at 07:10 deleted what was older than
	// three days; the rows of the day since are younger.
	cutoff := time.Date(2026, 12, 5, 7, 10, 0, 0, jst).Add(-3 * 24 * time.Hour)
	for _, c := range createdOf(t, a, 70001) {
		if c < cutoff.UnixMilli() {
			t.Fatalf("a row of %s is older than the retention on %s", time.UnixMilli(c).In(jst), last)
		}
	}
}

// TestRetentionHeldUntilScheduledBackup: on the normal schedule, a
// scheduled backup that fails at 03:30 (here the backup folder is read
// only) holds the run of 04:00; the run goes ahead once the hourly retry
// has written a backup (review: the guard only covered a backup and a run
// due in the same check; at 04:00 71 of 200 rows were left).
func TestRetentionHeldUntilScheduledBackup(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder that the user cannot write (POSIX permissions, not root)")
	}
	dir := t.TempDir()
	start := time.Date(2026, 11, 30, 2, 0, 0, 0, jst)
	a, clock, _ := reviewApp(t, dir, start)
	logs := jobsLogs(a)
	retentionChannel(t, a, start, 3, 200)
	backups := filepath.Join(dir, "backups")
	if err := os.MkdirAll(backups, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(backups, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(backups, 0o700) })
	tickTo := func(until time.Time) {
		for at := clock.Now().Add(time.Minute); !at.After(until); at = at.Add(time.Minute) {
			clock.Set(at)
			a.jobs.tick(t.Context(), at, at.Sub(start))
		}
	}
	tickTo(time.Date(2026, 11, 30, 4, 1, 0, 0, jst))
	if !strings.Contains(logs.String(), "scheduled backup failed") {
		t.Fatalf("the backup did not fail:\n%s", logs)
	}
	if n := len(createdOf(t, a, 70001)); n != 200 {
		t.Fatalf("pruned at 04:00 after the scheduled backup failed at 03:30: %d rows, want 200\n%s", n, logs)
	}
	if err := os.Chmod(backups, 0o700); err != nil {
		t.Fatal(err)
	}
	tickTo(time.Date(2026, 11, 30, 4, 31, 0, 0, jst))
	if got := scheduled(t, a); len(got) != 1 {
		t.Fatalf("scheduled backups after the retry: %v\n%s", got, logs)
	}
	if n := len(createdOf(t, a, 70001)); n >= 200 {
		t.Fatalf("not pruned after the retry wrote a backup: %d rows\n%s", n, logs)
	}
}
