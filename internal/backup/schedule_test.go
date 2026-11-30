// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package backup

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// TestRotate: the newest scheduled backup of each of the last keep_daily
// days and of each of the last keep_weekly weeks stays, and so does the
// newest one; manual and pre-migration backups are never deleted.
func TestRotate(t *testing.T) {
	dir := t.TempDir()
	m := New(Options{DataDir: dir})
	jst := time.FixedZone("JST", 9*3600)
	name := func(at time.Time, kind string) string {
		return "tomoshibi-" + at.UTC().Format("20060102-150405") + "Z-" + kind + ".tar.gz"
	}
	put := func(n string) {
		t.Helper()
		if err := os.MkdirAll(m.Dir(), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(m.Dir(), n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// 03:30 JST every day from Monday 2026-11-02 to Monday 2026-11-30, and
	// a second backup on 2026-11-30.
	var all []string
	for d := 0; d <= 28; d++ {
		at := time.Date(2026, 11, 2+d, 3, 30, 0, 0, jst)
		all = append(all, name(at, KindScheduled))
	}
	late := name(time.Date(2026, 11, 30, 9, 0, 0, 0, jst), KindScheduled)
	all = append(all, late)
	manual := name(time.Date(2026, 11, 3, 12, 0, 0, 0, jst), KindManual)
	pre := name(time.Date(2026, 11, 4, 12, 0, 0, 0, jst), KindPreMigration)
	for _, n := range append(all, manual, pre) {
		put(n)
	}
	deleted, err := m.Rotate(7, 4, jst)
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	list, _ := m.List()
	for _, b := range list {
		left = append(left, b.Name)
	}
	slices.Sort(left)
	// Daily: Nov 24..30 (the later one on the 30th). Weekly (ISO weeks
	// from Monday): the newest of the weeks of Nov 30, 23, 16 and 9:
	// Nov 30 (late), 29, 22 and 15.
	want := []string{
		manual, pre,
		name(time.Date(2026, 11, 15, 3, 30, 0, 0, jst), KindScheduled),
		name(time.Date(2026, 11, 22, 3, 30, 0, 0, jst), KindScheduled),
	}
	for d := 24; d <= 29; d++ {
		want = append(want, name(time.Date(2026, 11, d, 3, 30, 0, 0, jst), KindScheduled))
	}
	want = append(want, late)
	slices.Sort(want)
	if !slices.Equal(left, want) {
		t.Fatalf("kept %v\nwant %v", left, want)
	}
	if len(deleted)+len(left) != len(all)+2 {
		t.Fatalf("deleted %d, kept %d of %d", len(deleted), len(left), len(all)+2)
	}
	// Keeping nothing still keeps the newest scheduled backup.
	if _, err := m.Rotate(0, 0, jst); err != nil {
		t.Fatal(err)
	}
	list, _ = m.List()
	var sched []string
	for _, b := range list {
		if b.Kind == KindScheduled {
			sched = append(sched, b.Name)
		}
	}
	if !slices.Equal(sched, []string{late}) || len(list) != 3 {
		t.Fatalf("after keep 0: %v", list)
	}
}

// --- last-data: future-dated names ---

// TestRotateIgnoresFutureNames: a scheduled backup whose name carries a
// time after now (written while the clock was wrong, or copied in) takes
// neither the always-kept newest place nor a day or week: the newest
// backup up to now stays, and the future-dated one is left alone.
func TestRotateIgnoresFutureNames(t *testing.T) {
	m, _, now := newManager(t, nil) // 2026-11-30 03:15 UTC
	if err := os.MkdirAll(m.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	name := func(at time.Time) string {
		return "tomoshibi-" + at.UTC().Format("20060102-150405") + "Z-" + KindScheduled + ".tar.gz"
	}
	future := name(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	newest := name(now.Add(-15 * time.Minute))
	for _, n := range []string{future, newest, name(now.Add(-24 * time.Hour)), name(now.Add(-48 * time.Hour))} {
		if err := os.WriteFile(filepath.Join(m.Dir(), n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.Rotate(0, 0, time.UTC); err != nil {
		t.Fatal(err)
	}
	list, _ := m.List()
	var left []string
	for _, b := range list {
		left = append(left, b.Name)
	}
	if !slices.Equal(left, []string{future, newest}) {
		t.Fatalf("after keep 0 with a future-dated name: %v, want %v", left, []string{future, newest})
	}
	if _, err := m.Rotate(1, 0, time.UTC); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.List(); len(got) != 2 {
		t.Fatalf("after keep 1: %v", got)
	}
}

// --- end last-data ---
