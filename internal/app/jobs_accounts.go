// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"context"
	"time"

	"github.com/shunnag/tomoshibi/internal/auth"
)

// --- last-auth ---

// reapEvery is the period of the purge of expired sign-ups.
const reapEvery = time.Hour

// reapSignupsIfDue deletes, at the first tick and every hour after it, the
// accounts that were signed up for and never activated once their
// activation links have expired (auth.Service.ReapPending). After a check
// whose drift (how far the wall clock moved beyond the monotonic clock, up
// being the uptime) exceeds clockJumpLimit, the purge waits until the clock
// has run steadily for auth.LinkTTL of uptime: a clock set ahead makes
// every pending sign-up look expired, and by then every link issued before
// the jump has expired for real. A clock that is already wrong at the start
// is not detected.
func (j *jobs) reapSignupsIfDue(ctx context.Context, now time.Time, up, drift time.Duration) {
	if drift.Abs() > clockJumpLimit {
		j.reapHeld, j.lastReap = up+auth.LinkTTL, time.Time{} // the last purge was timed by the other clock
		j.log.Warn("sign-ups: the purge of expired sign-ups waits a day: the system clock jumped since the previous check (check the clock and its time source)",
			"jump", drift.Round(time.Second).String(), "now", now.UTC().Format(time.RFC3339))
	}
	if up < j.reapHeld {
		return
	}
	if !j.lastReap.IsZero() && now.Sub(j.lastReap) < reapEvery {
		return
	}
	j.lastReap = now
	if j.a.native.auth == nil {
		return
	}
	n, err := j.a.native.auth.ReapPending(ctx)
	if err != nil {
		j.log.Warn("expired sign-ups not deleted", "err", err)
		return
	}
	if n > 0 {
		j.log.Info("sign-ups that were never activated deleted after their links expired", "accounts", n)
	}
}

// --- end last-auth ---
