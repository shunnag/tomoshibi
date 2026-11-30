// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import (
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
)

// keyWarnPerMinute is the rate of wrong keys from one client above which a
// warning is logged while the throttle is off.
const keyWarnPerMinute = 60

// throttled reports whether the client at source has used up its wrong-key
// budget (ingest.failed_key_throttle failures per minute, a token bucket
// per client address): its requests are then answered 403 without a store
// lookup until the bucket refills. An unknown source is never throttled.
func (d *DeviceService) throttled(source string, at time.Time) bool {
	n := int(d.settings.Settings().Int(config.KeyIngestFailedKeyThrottle))
	return n > 0 && source != "" && d.failedKeys.Empty(source, n, at)
}

// keyFailed records a request rejected for a missing or wrong key (write,
// read or user key) from source. When the client's failures reach the
// per-minute rate (the throttle's, or keyWarnPerMinute while it is off) a
// warning is logged, at most once a minute per client.
func (d *DeviceService) keyFailed(source string, at time.Time) {
	if source == "" {
		return
	}
	n := int(d.settings.Settings().Int(config.KeyIngestFailedKeyThrottle))
	rate := n
	if rate <= 0 {
		rate = keyWarnPerMinute
	}
	d.failedKeys.Take(source, rate, at)
	if !d.failedKeys.Empty(source, rate, at) {
		return
	}
	if ok, suppressed := d.keyWarn.Allow(source, at); ok {
		d.log.Warn("repeated wrong keys from one client", "source", source, "per_minute", rate,
			"throttled", n > 0, "suppressed", suppressed)
	}
}
