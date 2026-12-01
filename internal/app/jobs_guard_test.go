// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/store"
)

// Guards of the background jobs (review of the scheduled backups and the
// retention pruner): future-dated backup names, the clock checks of the
// pruner and the free space of backups.

// jobsLogs sends the job log of a to a buffer.
func jobsLogs(a *App) *syncBuffer {
	logs := &syncBuffer{}
	a.jobs.log = slog.New(slog.NewTextHandler(logs, nil))
	return logs
}

// TestScheduledBackupIgnoresFutureNames: a scheduled backup whose name
// carries a time after now (written while the clock was wrong, or copied
// in) does not count as this period's backup: the nightly backups go on,
// it is not rotated away, and a warning names it once.
func TestScheduledBackupIgnoresFutureNames(t *testing.T) {
	a, clock := jobsApp(t, time.Date(2026, 11, 30, 3, 0, 0, 0, jst))
	j := a.jobs
	logs := jobsLogs(a)
	setSetting(t, a, config.KeyBackupKeepDaily, 2)
	setSetting(t, a, config.KeyBackupKeepWeekly, 0)
	future := "tomoshibi-20270101-000000Z-scheduled.tar.gz"
	if err := os.MkdirAll(j.backups.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(j.backups.Dir(), future), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	tick := func(at time.Time) {
		clock.Set(at)
		j.tick(t.Context(), at, time.Minute)
	}
	for d := 0; d < 3; d++ {
		tick(time.Date(2026, 11, 30+d, 3, 29, 0, 0, jst))
		tick(time.Date(2026, 11, 30+d, 3, 31, 0, 0, jst))
	}
	got := scheduled(t, a)
	if len(got) != 3 || got[0] != future || !strings.HasPrefix(got[1], "tomoshibi-20261201-183100Z") ||
		!strings.HasPrefix(got[2], "tomoshibi-20261130-183100Z") {
		t.Fatalf("scheduled backups with a future-dated name: %v", got)
	}
	if n := strings.Count(logs.String(), future); n != 1 {
		t.Fatalf("future-dated name logged %d times:\n%s", n, logs)
	}
}

// retentionChannel creates channel 70001 (user 1) with its own retention
// of days and n rows, one an hour, the newest created and received an
// hour before at.
func retentionChannel(t *testing.T, a *App, at time.Time, days int64, n int) {
	t.Helper()
	ctx := t.Context()
	if _, err := a.Store.Users().Create(ctx, store.UserCreate{ID: 1, Email: "o@example.invalid", Now: at}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.Store.Channels().Create(ctx, store.ChannelCreate{ID: 70001, UserID: 1, WriteKey: "k", ReadKey: "r", Now: at}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Store.Channels().Update(ctx, 70001, store.ChannelPatch{RetentionDays: &days, Now: at}); err != nil {
		t.Fatal(err)
	}
	for i := n; i >= 1; i-- {
		when := at.Add(-time.Duration(i) * time.Hour)
		pointAt(t, a, 70001, when, when)
	}
}

// TestRetentionDistrustsClock: the pruner holds a run, with a warning,
// when the wall clock moved more than an hour further than the monotonic
// clock since the previous check (a clock set years ahead for one minute
// deleted every row of every channel with a retention), and while now is
// more than 48 hours after the last trusted check (the checks after the
// jump, and a server started with a wrong clock). With the clock right
// again the night's run prunes.
func TestRetentionDistrustsClock(t *testing.T) {
	start := time.Date(2026, 11, 30, 3, 0, 0, 0, jst)
	a, clock := jobsApp(t, start)
	j := a.jobs
	logs := jobsLogs(a)
	setEnum(t, a, config.KeyBackupSchedule, "off")
	retentionChannel(t, a, start, 365, 200) // the newest row arrived at 02:00
	rows := func() int { return len(createdOf(t, a, 70001)) }
	tick := func(at time.Time, up time.Duration) {
		clock.Set(at)
		j.tick(t.Context(), at, up)
	}
	j.lastTick, j.lastUp = start, 0
	tick(time.Date(2026, 11, 30, 3, 59, 0, 0, jst), 59*time.Minute)
	// One minute later by the monotonic clock, the wall clock says 2036.
	tick(time.Date(2036, 1, 1, 4, 30, 0, 0, jst), time.Hour)
	if n := rows(); n != 200 {
		t.Fatalf("after a clock jump of ten years: %d rows, want 200", n)
	}
	if !strings.Contains(logs.String(), "retention: run held") || !strings.Contains(logs.String(), "clock") {
		t.Fatalf("no warning about the clock:\n%s", logs)
	}
	// The next checks look consistent again, but they are years after the
	// last trusted check: the run waits.
	tick(time.Date(2036, 1, 1, 4, 31, 0, 0, jst), time.Hour+time.Minute)
	tick(time.Date(2036, 1, 1, 4, 32, 0, 0, jst), time.Hour+2*time.Minute)
	if n := rows(); n != 200 {
		t.Fatalf("the check after the jump: %d rows, want 200", n)
	}

	if !strings.Contains(logs.String(), "48 hours after the last check") {
		t.Fatalf("no warning about the last trusted check:\n%s", logs)
	}

	// A start with the clock in 2036: the catch-up run after an hour is
	// held, the last trusted check being ten years back.
	j.begin(t.Context(), time.Date(2036, 1, 2, 12, 0, 0, 0, jst))
	tick(time.Date(2036, 1, 2, 13, 0, 0, 0, jst), time.Hour)
	if n := rows(); n != 200 {
		t.Fatalf("catch-up with the clock in 2036: %d rows, want 200", n)
	}

	// With the clock right again the night's run prunes: rows older than
	// 3 days with a retention of 3 days.
	days := int64(3)
	if _, err := a.Store.Channels().Update(t.Context(), 70001, store.ChannelPatch{RetentionDays: &days, Now: start}); err != nil {
		t.Fatal(err)
	}
	j.begin(t.Context(), time.Date(2026, 12, 1, 3, 0, 0, 0, jst))
	tick(time.Date(2026, 12, 1, 3, 59, 0, 0, jst), 59*time.Minute)
	tick(time.Date(2026, 12, 1, 4, 0, 30, 0, jst), time.Hour)
	want := 0
	cutoff := time.Date(2026, 12, 1, 4, 0, 30, 0, jst).Add(-3 * 24 * time.Hour)
	for i := 1; i <= 200; i++ {
		if !start.Add(-time.Duration(i) * time.Hour).Before(cutoff) {
			want++
		}
	}
	if n := rows(); n != want {
		t.Fatalf("run with the right clock: %d rows, want %d", n, want)
	}
}

// TestRetentionNotAfterFailedBackup: with scheduled backups on, the
// pruner does not run in a check whose scheduled backup failed (here the
// catch-up after a start, where both are due); the run waits for a
// backup.
func TestRetentionNotAfterFailedBackup(t *testing.T) {
	start := time.Date(2026, 11, 30, 11, 0, 0, 0, jst)
	a, clock := jobsApp(t, start)
	j := a.jobs
	logs := jobsLogs(a)
	retentionChannel(t, a, start, 3, 200)
	// The backup directory cannot be created or listed: every backup fails.
	if err := os.WriteFile(j.backups.Dir(), []byte("in the way"), 0o600); err != nil {
		t.Fatal(err)
	}
	j.lastTick, j.lastUp = start, 0
	clock.Set(start.Add(time.Hour))
	j.tick(t.Context(), start.Add(time.Hour), time.Hour)
	if n := len(createdOf(t, a, 70001)); n != 200 {
		t.Fatalf("pruned in the check of a failed backup: %d rows, want 200", n)
	}
	if !strings.Contains(logs.String(), "scheduled backup") || !strings.Contains(logs.String(), "retention: run held") {
		t.Fatalf("logs:\n%s", logs)
	}
	if w := j.retentionWarnings(); !slices.Equal(w, []string{warnBackupHold}) {
		t.Fatalf("warnings while held for a backup: %v", w)
	}
	// With scheduled backups off the same check prunes.
	setEnum(t, a, config.KeyBackupSchedule, "off")
	j.lastPrune = time.Time{}
	clock.Set(start.Add(time.Hour + time.Minute))
	j.tick(t.Context(), start.Add(time.Hour+time.Minute), time.Hour+time.Minute)
	if n := len(createdOf(t, a, 70001)); n >= 200 {
		t.Fatalf("not pruned with backups off: %d rows", n)
	}
}
