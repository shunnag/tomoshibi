// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/store"
)

// Clock trust of the retention pruner: the hold after a long gap and its
// end, the limited cutoff, the arrival reference and the warnings of the
// admin system page.

// TestRetentionHoldEndsAndCutoffSteps: after ten days off, the server
// holds pruning (system page: clock_hold) until it has run for 48 hours
// without a large clock jump; the run then counts its cutoff from at most 48
// hours after the previous run's base (kept in the database across the
// restart; system page: cutoff_limited), and later nights catch up.
func TestRetentionHoldEndsAndCutoffSteps(t *testing.T) {
	dir := t.TempDir()
	t0 := time.Date(2026, 11, 30, 3, 0, 0, 0, jst)
	a, clock, closeApp := reviewApp(t, dir, t0)
	setEnum(t, a, config.KeyBackupSchedule, "off")
	retentionChannel(t, a, t0, 3, 480) // hourly for 20 days, the newest at 02:00
	if _, _, err := a.Store.Channels().Create(t.Context(), store.ChannelCreate{ID: 70002, UserID: 1, WriteKey: "k2", ReadKey: "r2", Now: t0}); err != nil {
		t.Fatal(err)
	}
	rowsSince := func(a *App, cutoff time.Time) (n, older int) {
		for _, c := range createdOf(t, a, 70001) {
			n++
			if c < cutoff.UnixMilli() {
				older++
			}
		}
		return n, older
	}
	first := time.Date(2026, 11, 30, 4, 0, 30, 0, jst)
	for _, at := range []time.Time{t0.Add(59 * time.Minute), first} {
		clock.Set(at)
		a.jobs.tick(t.Context(), at, at.Sub(t0))
	}
	if _, older := rowsSince(a, first.Add(-3*24*time.Hour)); older != 0 {
		t.Fatalf("first run: %d rows older than its cutoff", older)
	}
	if err := closeApp(); err != nil {
		t.Fatal(err)
	}

	// Ten days off; the clock is right, devices post every hour.
	t1 := time.Date(2026, 12, 10, 12, 0, 0, 0, jst)
	b, clock, _ := reviewApp(t, dir, t1)
	logs := jobsLogs(b)
	j := b.jobs
	before, _ := rowsSince(b, t0)
	tick := func(at time.Time, up time.Duration) {
		clock.Set(at)
		if at.Minute() == 0 {
			pointAt(t, b, 70002, at, at)
		}
		j.tick(t.Context(), at, up)
	}
	for up := 10 * time.Minute; up < holdRelease; up += 10 * time.Minute {
		tick(t1.Add(up), up)
		if n, _ := rowsSince(b, t0); n != before {
			t.Fatalf("pruned during the hold at %s of uptime: %d rows, were %d", up, n, before)
		}
		if w := j.retentionWarnings(); !slices.Equal(w, []string{warnClockHold}) {
			t.Fatalf("warnings during the hold at %s of uptime: %v", up, w)
		}
	}
	if !strings.Contains(logs.String(), "48 hours after the last check") {
		t.Fatalf("hold not logged:\n%s", logs)
	}
	// 48 hours of running: the run goes ahead, its base 48 hours after
	// the previous run's.
	tick(t1.Add(holdRelease), holdRelease)
	base := first.Add(cutoffStep)
	if n, older := rowsSince(b, base.Add(-3*24*time.Hour)); older != 0 || n != 22 {
		t.Fatalf("run after the hold: %d rows, %d older than its cutoff; want 22 and 0", n, older)
	}
	if w := j.retentionWarnings(); !slices.Equal(w, []string{warnCutoffLimited}) {
		t.Fatalf("warnings after the hold: %v", w)
	}
	if v, ok, err := b.Store.Maintenance().JobMark(t.Context(), markBase); err != nil || !ok || v != base.UnixMilli() {
		t.Fatalf("stored cutoff base %d %t %v, want %d", v, ok, err, base.UnixMilli())
	}
	for _, want := range []string{"pruning resumes", "cutoff limited"} {
		if !strings.Contains(logs.String(), want) {
			t.Fatalf("log lacks %q:\n%s", want, logs)
		}
	}
	// The next night catches up two more days.
	night := time.Date(2026, 12, 13, 4, 10, 0, 0, jst)
	for up := holdRelease + 10*time.Minute; !t1.Add(up).After(night); up += 10 * time.Minute {
		tick(t1.Add(up), up)
	}
	if n, _ := rowsSince(b, t0); n != 0 {
		t.Fatalf("the next night: %d rows left, want 0", n)
	}
}

// TestRetentionHoldEndsOnNightlySleeper: a host that sleeps every night
// and once slept for 60 hours leaves the hold after 48 hours of running
// (the nightly sleeps do not start the 48 hours over; time asleep does
// not count), then catches up 48 hours a night.
func TestRetentionHoldEndsOnNightlySleeper(t *testing.T) {
	start := time.Date(2026, 11, 30, 7, 0, 0, 0, jst)
	a, clock := jobsApp(t, start)
	j := a.jobs
	retentionChannel(t, a, start, 3, 0)
	up := time.Duration(0)
	awake := func(morning time.Time, hours int) {
		for m := 0; m <= hours*60; m += 10 {
			at := morning.Add(time.Duration(m) * time.Minute)
			if m > 0 {
				up += 10 * time.Minute
			}
			if m%60 == 0 {
				pointAt(t, a, 70001, at, at)
			}
			clock.Set(at)
			j.tick(t.Context(), at, up)
		}
		up += time.Minute // asleep until the next morning
	}
	for day := 0; day <= 2; day++ {
		awake(start.AddDate(0, 0, day), 16)
	}
	// Asleep from Dec 2, 23:00 to Dec 5, 11:00 (60 hours).
	awake(time.Date(2026, 12, 5, 11, 0, 0, 0, jst), 12)
	if w := j.retentionWarnings(); !slices.Equal(w, []string{warnClockHold}) {
		t.Fatalf("warnings after 60 hours asleep: %v", w)
	}
	for day := 6; day <= 12; day++ {
		awake(time.Date(2026, 11, 30+day, 7, 0, 0, 0, jst), 16)
	}
	cutoff := time.Date(2026, 12, 12, 7, 10, 0, 0, jst).Add(-3 * 24 * time.Hour)
	for _, c := range createdOf(t, a, 70001) {
		if c < cutoff.UnixMilli() {
			t.Fatalf("a row of %s is left after a week of nights; want none before %s (warnings %v)",
				time.UnixMilli(c).In(jst), cutoff, j.retentionWarnings())
		}
	}
	if w := j.retentionWarnings(); len(w) != 0 {
		t.Fatalf("warnings after catching up: %v", w)
	}
}

// TestRetentionWaitsForArrival: a run waits while now is more than two
// days after the newest arrival (no data, or a wrong clock), and goes
// ahead at the first check after data arrives again.
func TestRetentionWaitsForArrival(t *testing.T) {
	t0 := time.Date(2026, 11, 30, 3, 0, 0, 0, jst)
	a, clock := jobsApp(t, t0)
	logs := jobsLogs(a)
	setEnum(t, a, config.KeyBackupSchedule, "off")
	retentionChannel(t, a, t0.Add(-72*time.Hour), 3, 200) // the newest arrived 73 hours ago
	tick := func(at time.Time) {
		clock.Set(at)
		a.jobs.tick(t.Context(), at, at.Sub(t0))
	}
	tick(t0.Add(59 * time.Minute))
	tick(t0.Add(time.Hour + 30*time.Second))
	if n := len(createdOf(t, a, 70001)); n != 200 {
		t.Fatalf("pruned three days after the newest arrival: %d rows", n)
	}
	if !strings.Contains(logs.String(), "newest arrival") {
		t.Fatalf("no warning:\n%s", logs)
	}
	at := t0.Add(time.Hour + 90*time.Second)
	pointAt(t, a, 70001, at, at)
	tick(at)
	if n := len(createdOf(t, a, 70001)); n != 1 {
		t.Fatalf("after data arrived again: %d rows, want 1 (the new one)", n)
	}
}

// TestRetentionHoldQuietWithoutRetention: without any retention set, a
// hold logs nothing and shows no warning (there is nothing to delete).
func TestRetentionHoldQuietWithoutRetention(t *testing.T) {
	t0 := time.Date(2026, 11, 30, 3, 0, 0, 0, jst)
	a, clock := jobsApp(t, t0)
	logs := jobsLogs(a)
	j := a.jobs
	clock.Set(t0.Add(time.Minute))
	j.tick(t.Context(), t0.Add(time.Minute), time.Minute)
	later := t0.Add(10 * 24 * time.Hour)
	j.begin(t.Context(), later)
	for up := 10 * time.Minute; up <= 3*time.Hour; up += 10 * time.Minute {
		clock.Set(later.Add(up))
		j.tick(t.Context(), later.Add(up), up)
	}
	if w := j.retentionWarnings(); len(w) != 0 || strings.Contains(logs.String(), "retention") {
		t.Fatalf("warnings %v, logs:\n%s", w, logs)
	}
}

// TestRetentionWarningsOnSystemPage: the admin system page reports the
// hold of the pruner (SystemInfo.retentionWarnings, validated against
// api/openapi.yaml) and nothing while the clock is trusted.
func TestRetentionWarningsOnSystemPage(t *testing.T) {
	e := newAdminEnv(t)
	setSetting(t, e.a, config.KeyRetentionDays, 30)
	j := e.a.jobs
	now := e.clock.Now().Add(time.Minute)
	e.clock.Set(now)
	j.tick(t.Context(), now, time.Minute)
	var sys struct{ RetentionWarnings []string }
	e.owner.expect("GET", "/api/t1/admin/system", nil, nil, 200).json(t, &sys)
	if len(sys.RetentionWarnings) != 0 {
		t.Fatalf("warnings with a trusted clock: %v", sys.RetentionWarnings)
	}
	later := now.Add(10 * 24 * time.Hour) // a restart ten days later
	e.clock.Set(later)
	j.begin(t.Context(), later)
	e.clock.Set(later.Add(time.Minute))
	j.tick(t.Context(), later.Add(time.Minute), time.Minute)
	e.owner.expect("GET", "/api/t1/admin/system", nil, nil, 200).json(t, &sys)
	if !slices.Equal(sys.RetentionWarnings, []string{"clock_hold"}) {
		t.Fatalf("warnings after ten days off: %v", sys.RetentionWarnings)
	}
}
