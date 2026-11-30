// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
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
