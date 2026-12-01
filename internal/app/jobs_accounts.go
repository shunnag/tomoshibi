// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"context"
	"time"
)

// --- last-auth ---

// reapEvery is the period of the purge of expired sign-ups.
const reapEvery = time.Hour

// reapSignupsIfDue deletes, at the first tick and every hour after it, the
// accounts that were signed up for and never activated once their
// activation links have expired (auth.Service.ReapPending).
func (j *jobs) reapSignupsIfDue(ctx context.Context, now time.Time) {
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
