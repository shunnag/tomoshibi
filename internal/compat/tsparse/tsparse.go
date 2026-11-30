// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package tsparse

import (
	"errors"
	"time"
)

// ErrUnparseable means the value matches no accepted form (SPEC C9) or lies
// outside years 0001..9999 (C11).
var ErrUnparseable = errors.New("tsparse: unparseable timestamp")

// Zone says how a zone-less date-time is interpreted.
type Zone uint8

// Zone values.
const (
	ZoneInstance Zone = iota // wall-clock time in the instance time zone
	ZoneUTC
)

// Rules carry the zone decisions for one channel: the effective rule for
// the space form and for the T form, already combining the instance option
// compat.zoneless_t and the channel's createdZone (C5, C5a, C6).
type Rules struct {
	Instance *time.Location // instance time zone (default Asia/Tokyo)
	Space    Zone           // zone-less "YYYY-MM-DD HH:mm:ss" and date-only values
	T        Zone           // zone-less "YYYY-MM-DDTHH:mm:ss"
}

// RulesFor combines the channel setting (auto | local | utc) and the
// instance option compat.zoneless_t (utc | local) into Rules (C5a, C6).
func RulesFor(instance *time.Location, channelZone, zonelessT string) Rules {
	panic("tsparse: not implemented (M1 W3c)")
}

// FromNumber converts a numeric created value: epoch milliseconds, or epoch
// seconds when seconds is set (C2, C3). Fractions below a millisecond are
// truncated (C10).
func FromNumber(v float64, seconds bool) (int64, error) {
	panic("tsparse: not implemented (M1 W3c)")
}

// FromString parses a created string: a digit string as a number (C4),
// otherwise the date-time forms C5-C8 under r. The result is epoch
// milliseconds UTC.
func FromString(s string, seconds bool, r Rules) (int64, error) {
	panic("tsparse: not implemented (M1 W3c)")
}

// HasTime reports whether a start value carries a time part; a date-only
// start selects the "days" read mode (SPEC 1.7).
func HasTime(s string) bool {
	panic("tsparse: not implemented (M1 W3c)")
}

// Day parses a date= value (zero padding optional: "2020-1-5") and returns
// the inclusive millisecond bounds of that calendar day in loc.
func Day(s string, loc *time.Location) (from, to int64, err error) {
	panic("tsparse: not implemented (M1 W3c)")
}

// FormatMillis formats epoch milliseconds as YYYY-MM-DDTHH:mm:ss.sssZ
// (SPEC 1.2).
func FormatMillis(ms int64) string {
	panic("tsparse: not implemented (M1 W3c)")
}
