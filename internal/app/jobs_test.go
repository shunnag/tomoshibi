// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/backup"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

var jst = time.FixedZone("JST", 9*3600)

// setEnum stores a string setting and reloads the settings.
func setEnum(t *testing.T, a *App, key, v string) {
	t.Helper()
	if _, err := config.Normalize(key, v); err != nil {
		t.Fatal(err)
	}
	if err := a.Store.Settings().Set(t.Context(), key, strconv.Quote(v), 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := a.ReloadSettings(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// jobsApp is an app on a fake clock whose job loop never ticks by itself
// within a test (the ticks below are explicit).
func jobsApp(t *testing.T, at time.Time) (*App, *core.FakeClock) {
	t.Helper()
	clock := core.NewFakeClock(at)
	a, err := New(t.Context(), Options{DataDir: t.TempDir(), Clock: clock, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	return a, clock
}

func scheduled(t *testing.T, a *App) []string {
	t.Helper()
	list, err := a.jobs.backups.List()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, b := range list {
		if b.Kind == backup.KindScheduled {
			out = append(out, b.Name)
		}
	}
	return out
}

// TestScheduledBackups: with backup.schedule daily a backup is written
// when the server runs at 03:30 in the instance zone, once; old ones are
// rotated by keep_daily; a missed night is made up once the server has
// been running for an hour; weekly runs on Sundays; off writes none.
func TestScheduledBackups(t *testing.T) {
	a, clock := jobsApp(t, time.Date(2026, 11, 30, 3, 0, 0, 0, jst)) // a Monday
	j := a.jobs
	setSetting(t, a, config.KeyBackupKeepDaily, 3)
	setSetting(t, a, config.KeyBackupKeepWeekly, 0)
	tick := func(at time.Time, up time.Duration) {
		clock.Set(at)
		j.tick(t.Context(), at, up)
	}
	tick(time.Date(2026, 11, 30, 3, 29, 0, 0, jst), time.Minute)
	if got := scheduled(t, a); len(got) != 0 {
		t.Fatalf("before 03:30: %v", got)
	}
	tick(time.Date(2026, 11, 30, 3, 30, 30, 0, jst), time.Minute)
	tick(time.Date(2026, 11, 30, 3, 31, 30, 0, jst), time.Minute)
	if got := scheduled(t, a); len(got) != 1 || !strings.HasPrefix(got[0], "tomoshibi-20261129-183030Z") {
		t.Fatalf("at 03:30: %v", got)
	}
	// Five more nights: keep_daily 3 keeps the newest three.
	for d := 1; d <= 5; d++ {
		tick(time.Date(2026, 11, 30+d, 3, 29, 0, 0, jst), time.Minute)
		tick(time.Date(2026, 11, 30+d, 3, 31, 0, 0, jst), time.Minute)
	}
	if got := scheduled(t, a); len(got) != 3 || !strings.HasPrefix(got[0], "tomoshibi-20261204-183100Z") {
		t.Fatalf("after six nights: %v", got)
	}
	// The server is off at 03:30 on Dec 6 and starts at 08:50. It catches
	// up once it has run for an hour, not before.
	j.lastTick = time.Date(2026, 12, 6, 8, 50, 0, 0, jst)
	tick(time.Date(2026, 12, 6, 9, 0, 0, 0, jst), 10*time.Minute)
	if got := scheduled(t, a); !strings.HasPrefix(got[0], "tomoshibi-20261204-") {
		t.Fatalf("missed night, after 10 minutes: %v", got)
	}
	tick(time.Date(2026, 12, 6, 9, 50, 0, 0, jst), time.Hour)
	if got := scheduled(t, a); !strings.HasPrefix(got[0], "tomoshibi-20261206-005000Z") {
		t.Fatalf("missed night, after an hour: %v", got)
	}
	tick(time.Date(2026, 12, 6, 11, 0, 0, 0, jst), 2*time.Hour)
	if got := scheduled(t, a); len(got) != 3 || !strings.HasPrefix(got[0], "tomoshibi-20261206-005000Z") {
		t.Fatalf("made up twice: %v", got)
	}
	// Weekly: only Sundays (Dec 13); off: none.
	setEnum(t, a, config.KeyBackupSchedule, "weekly")
	for d := 7; d <= 13; d++ {
		tick(time.Date(2026, 12, d, 3, 29, 0, 0, jst), time.Minute)
		tick(time.Date(2026, 12, d, 3, 31, 0, 0, jst), time.Minute)
	}
	got := scheduled(t, a)
	if !strings.HasPrefix(got[0], "tomoshibi-20261212-183100Z") || strings.HasPrefix(got[1], "tomoshibi-2026121") {
		t.Fatalf("weekly: %v", got)
	}
	setEnum(t, a, config.KeyBackupSchedule, "off")
	before := scheduled(t, a)
	tick(time.Date(2026, 12, 20, 3, 29, 0, 0, jst), 5*time.Hour)
	tick(time.Date(2026, 12, 20, 3, 31, 0, 0, jst), 5*time.Hour)
	if got := scheduled(t, a); !slices.Equal(got, before) {
		t.Fatalf("off: %v, before %v", got, before)
	}
}

// pointAt stores one row of channel ch created at created and received at
// received.
func pointAt(t *testing.T, a *App, ch int64, created, received time.Time) {
	t.Helper()
	p := domain.Point{Created: created.UnixMilli()}
	p.SetValue(0, 1)
	if _, err := a.Store.Points().Ingest(t.Context(), store.IngestBatch{Channel: ch, Points: []domain.Point{p},
		Now: received.UnixMilli(), Day: received.Format("2006-01-02")}); err != nil {
		t.Fatal(err)
	}
}

func createdOf(t *testing.T, a *App, ch int64) []int64 {
	t.Helper()
	rows, err := a.Store.Points().Query(t.Context(), store.PointQuery{Channel: ch, From: math.MinInt64, To: math.MaxInt64})
	if err != nil {
		t.Fatal(err)
	}
	var out []int64
	for _, p := range rows {
		out = append(out, p.Created)
	}
	slices.Sort(out)
	return out
}

// TestRetention: the nightly job at 04:00 deletes rows older than each
// channel's retention (the override, else retention.days) by created, and
// rows created before 2000 by arrival; channels whose retention is 0 or
// unset (with retention.days 0) are never touched.
func TestRetention(t *testing.T) {
	night := time.Date(2026, 11, 30, 3, 0, 0, 0, jst)
	a, clock := jobsApp(t, night)
	j := a.jobs
	ctx := t.Context()
	ten, zero := int64(10), int64(0)
	mk := func(id int64, override *int64) {
		t.Helper()
		if _, _, err := a.Store.Channels().Create(ctx, store.ChannelCreate{ID: id, UserID: 1, WriteKey: "k", ReadKey: "r", Now: night}); err != nil {
			t.Fatal(err)
		}
		if override != nil {
			if _, err := a.Store.Channels().Update(ctx, id, store.ChannelPatch{RetentionDays: override, Now: night}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := a.Store.Users().Create(ctx, store.UserCreate{ID: 1, Email: "o@example.invalid", Now: night}); err != nil {
		t.Fatal(err)
	}
	day := 24 * time.Hour
	early := time.Date(1970, 1, 1, 0, 0, 1, 0, time.UTC) // a relative-time capture
	early2 := early.Add(time.Second)
	for _, c := range []struct {
		id       int64
		override *int64
	}{{70001, nil}, {70002, &ten}, {70003, &zero}, {70004, nil}} {
		mk(c.id, c.override)
		for _, age := range []time.Duration{40 * day, 20 * day, 5 * day} {
			pointAt(t, a, c.id, night.Add(-age), night.Add(-age))
		}
		pointAt(t, a, c.id, early, night.Add(-40*day))
		pointAt(t, a, c.id, early2, night.Add(-day))
	}
	setSetting(t, a, config.KeyRetentionDays, 30)
	all := []int64{early.UnixMilli(), early2.UnixMilli(), night.Add(-40 * day).UnixMilli(), night.Add(-20 * day).UnixMilli(), night.Add(-5 * day).UnixMilli()}
	tick := func(at time.Time) {
		clock.Set(at)
		j.tick(ctx, at, time.Minute)
	}
	tick(time.Date(2026, 11, 30, 3, 59, 0, 0, jst))
	for _, id := range []int64{70001, 70002, 70003, 70004} {
		if got := createdOf(t, a, id); !slices.Equal(got, all) {
			t.Fatalf("channel %d before 04:00: %v", id, got)
		}
	}
	tick(time.Date(2026, 11, 30, 4, 0, 30, 0, jst))
	want := map[int64][]int64{
		70001: {all[1], all[3], all[4]}, // 30 days (instance)
		70002: {all[1], all[4]},         // 10 days (override)
		70003: all,                      // 0 = forever (override)
		70004: {all[1], all[3], all[4]}, // 30 days (instance)
	}
	for id, w := range want {
		if got := createdOf(t, a, id); !slices.Equal(got, w) {
			t.Errorf("channel %d after 04:00: %v, want %v", id, got, w)
		}
	}
	// With retention.days 0 only the channel with its own retention is
	// pruned the next night; old rows of the others stay.
	setSetting(t, a, config.KeyRetentionDays, 0)
	next := night.Add(day)
	pointAt(t, a, 70004, next.Add(-90*day), next.Add(-90*day))
	pointAt(t, a, 70002, next.Add(-11*day), next.Add(-time.Hour))
	tick(time.Date(2026, 12, 1, 3, 59, 0, 0, jst))
	tick(time.Date(2026, 12, 1, 4, 1, 0, 0, jst))
	if got := createdOf(t, a, 70004); len(got) != 4 || got[0] != early2.UnixMilli() {
		t.Errorf("channel without retention: %v", got)
	}
	if got := createdOf(t, a, 70002); len(got) != 2 {
		t.Errorf("channel with 10 days the next night: %v", got)
	}
	// After a start the job runs once when the server has been up an hour.
	// (The row arrives in the night: the pruner skips a run more than two
	// days after the newest arrival.)
	pointAt(t, a, 70002, next.Add(-30*day), next)
	j.lastPrune = time.Time{}
	clock.Set(time.Date(2026, 12, 1, 12, 0, 0, 0, jst))
	j.tick(ctx, clock.Now(), 30*time.Minute)
	if got := createdOf(t, a, 70002); len(got) != 3 {
		t.Errorf("before an hour of uptime: %v", got)
	}
	j.tick(ctx, clock.Now().Add(time.Minute), time.Hour)
	if got := createdOf(t, a, 70002); len(got) != 2 {
		t.Errorf("after an hour of uptime: %v", got)
	}
}

// TestImportPurgeHourly: the job loop purges abandoned previews every
// hour.
func TestImportPurgeHourly(t *testing.T) {
	a, clock := jobsApp(t, time.Date(2026, 11, 30, 12, 0, 0, 0, jst))
	ctx := t.Context()
	if _, err := a.Store.Users().Create(ctx, store.UserCreate{ID: 1, Email: "o@example.invalid", Now: clock.Now()}); err != nil {
		t.Fatal(err)
	}
	c, _, err := a.Store.Channels().Create(ctx, store.ChannelCreate{UserID: 1, WriteKey: "k", ReadKey: "r", Now: clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	member := domain.Actor{UserID: 1, Role: domain.RoleMember, Session: domain.SessionFull}
	s, err := a.jobs.imports.Stage(bytes.NewReader([]byte("created,d1\r\n2026-11-01T00:00:00Z,1\r\n")))
	if err != nil {
		t.Fatal(err)
	}
	p, err := a.jobs.imports.Upload(ctx, member, c.ID, "a.csv", s, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(23 * time.Hour)
	a.jobs.tick(ctx, clock.Now(), time.Minute)
	if _, err := a.Store.Imports().Batch(ctx, p.Batch.ID); err != nil {
		t.Fatalf("preview of 23 h: %v", err)
	}
	clock.Advance(2 * time.Hour)
	a.jobs.tick(ctx, clock.Now(), time.Minute)
	if _, err := a.Store.Imports().Batch(ctx, p.Batch.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("preview of 25 h: %v", err)
	}
}
