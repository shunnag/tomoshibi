// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// --- last-auth ---

// TestSignupPurgeAfterClockJump: the hourly purge of sign-ups that were
// never activated does not trust a clock that jumped. After the wall clock
// moved two days further than the monotonic clock, every pending sign-up
// looked expired and was deleted at the next hourly run (review). The purge
// now waits until the clock has run steadily for as long as an activation
// link lives, and then deletes what has expired by then. After a clock set
// back, the time of the last purge, now in the future, does not hold the
// purge back once the day has passed.
func TestSignupPurgeAfterClockJump(t *testing.T) {
	start := time.Date(2026, 11, 30, 12, 0, 0, 0, jst)
	a, clock := jobsApp(t, start)
	j := a.jobs
	logs := jobsLogs(a)
	setEnum(t, a, config.KeyBackupSchedule, "off")
	tick := func(at time.Time, up time.Duration) {
		clock.Set(at)
		j.tick(t.Context(), at, up)
	}
	pendingOf := func(email string) bool {
		u, err := a.Store.Users().ByEmail(t.Context(), email)
		if errors.Is(err, store.ErrNotFound) {
			return false
		}
		if err != nil {
			t.Fatal(err)
		}
		return u.State == domain.UserPending
	}
	pending := func() bool { return pendingOf("new@example.invalid") }
	j.lastTick, j.lastUp = start, 0
	tick(start.Add(time.Minute), time.Minute) // the first purge
	if _, err := a.native.auth.Signup(t.Context(), "new@example.invalid", "ja", "192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	tick(start.Add(2*time.Minute), 2*time.Minute)
	// One minute later by the monotonic clock, the wall clock is two days on.
	jump := start.Add(48*time.Hour + 3*time.Minute)
	tick(jump, 3*time.Minute)
	if !pending() {
		t.Fatal("pending sign-up deleted at a clock jump of two days")
	}
	for h := 1; h < 24; h++ {
		tick(jump.Add(time.Duration(h)*time.Hour), 3*time.Minute+time.Duration(h)*time.Hour)
		if !pending() {
			t.Fatalf("pending sign-up deleted %d h after a clock jump of two days", h)
		}
	}
	if !strings.Contains(logs.String(), "sign-up") || !strings.Contains(logs.String(), "clock") {
		t.Errorf("no warning about the clock:\n%s", logs)
	}
	// A day after the jump by the monotonic clock the link has expired for
	// real: the purge runs again and deletes the account.
	now, up := jump.Add(24*time.Hour), 3*time.Minute+24*time.Hour
	tick(now, up)
	if pending() {
		t.Fatal("expired sign-up kept a day after the clock jump")
	}

	// The clock is set back three days.
	back, upBack := now.Add(-72*time.Hour+time.Minute), up+time.Minute
	tick(back, upBack)
	if _, err := a.native.auth.Signup(t.Context(), "late@example.invalid", "ja", "192.0.2.2"); err != nil {
		t.Fatal(err)
	}
	for h := 1; h <= 25; h++ {
		tick(back.Add(time.Duration(h)*time.Hour), upBack+time.Duration(h)*time.Hour)
	}
	if pendingOf("late@example.invalid") {
		t.Fatal("expired sign-up kept 25 h after the clock was set back")
	}
}

// --- end last-auth ---
