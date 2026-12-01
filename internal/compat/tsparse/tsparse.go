// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package tsparse

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrUnparseable means the value matches no accepted form (SPEC C9) or lies
// outside years 0001..9999 (C11).
var ErrUnparseable = errors.New("tsparse: unparseable timestamp")

const (
	minMillis  = -62135596800000 // 0001-01-01T00:00:00.000Z
	maxMillis  = 253402300799999 // 9999-12-31T23:59:59.999Z
	wireLayout = "2006-01-02T15:04:05.000Z"
)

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

var tokyoLocation = sync.OnceValue(func() *time.Location {
	loc, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		// The server embeds tzdata. Keep JST available to standalone callers.
		return time.FixedZone("JST", 9*60*60)
	}
	return loc
})

func instanceLocation(loc *time.Location) *time.Location {
	if loc == nil {
		return tokyoLocation()
	}
	return loc
}

// RulesFor combines the channel setting (auto | local | utc) and the
// instance option compat.zoneless_t (utc | local) into Rules (C5a, C6).
func RulesFor(instance *time.Location, channelZone, zonelessT string) Rules {
	r := Rules{Instance: instanceLocation(instance), Space: ZoneInstance, T: ZoneUTC}
	switch channelZone {
	case "local":
		r.T = ZoneInstance
	case "utc":
		r.Space = ZoneUTC
	default: // auto or unset
		if zonelessT == "local" {
			r.T = ZoneInstance
		}
	}
	return r
}

func checkedMillis(ms int64) (int64, error) {
	if ms < minMillis || ms > maxMillis {
		return 0, ErrUnparseable
	}
	return ms, nil
}

// FromNumber converts a numeric created value: epoch milliseconds, or epoch
// seconds when seconds is set (C2, C3). Fractions below a millisecond are
// truncated toward zero (C10).
func FromNumber(v float64, seconds bool) (int64, error) {
	// Scale the decimal spelling: multiplying a float such as 1.001 by 1000
	// can put a whole millisecond just below its integer boundary.
	return decimalMillis(strconv.FormatFloat(v, 'f', -1, 64), seconds)
}

// decimalMillis accepts a signed sequence of digits with an optional fraction.
// Truncate the fraction in decimal so even long form values retain the right ms.
func decimalMillis(s string, seconds bool) (int64, error) {
	negative := strings.HasPrefix(s, "-")
	if negative || strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	whole, fraction, dot := strings.Cut(s, ".")
	n, err := strconv.ParseUint(whole, 10, 64)
	if err != nil || n > maxMillis || (dot && fraction == "") {
		return 0, ErrUnparseable
	}
	ms := int64(n)
	if seconds {
		ms *= 1000
	}
	for i := 0; i < len(fraction); i++ {
		d := fraction[i]
		if d < '0' || d > '9' {
			return 0, ErrUnparseable
		}
		if seconds && i < 3 {
			ms += int64(d-'0') * [...]int64{100, 10, 1}[i]
		}
	}
	if negative {
		ms = -ms
	}
	return checkedMillis(ms)
}

// Capture the clock, then either an explicit zone or a bare hh:mm left by
// query decoding of '+' (T12). A date and its separator are parsed separately.
var clockForm = regexp.MustCompile(`^(\d{1,2}:\d{1,2}:\d{1,2}(?:\.\d{1,9})?)(?: ?(Z|[+-]\d{2}(?::?\d{2})?)| (\d{2}:\d{2}))?$`)

// FromString parses a created string: a digit string as a number (C4),
// otherwise the date-time forms C5-C8 under r. The result is epoch
// milliseconds UTC. The caller handles C1 before parsing and C9 on error.
func FromString(s string, seconds bool, r Rules) (int64, error) {
	if len(s) < 5 || (s[4] != '-' && s[4] != '/') {
		return decimalMillis(s, seconds)
	}

	zone := r.Space
	separator := ""
	offset := ""
	if i := strings.IndexAny(s, " T"); i >= 0 {
		separator = s[i : i+1]
		if separator == "T" {
			zone = r.T
		}
		clock := clockForm.FindStringSubmatch(s[i+1:])
		if clock == nil {
			return 0, ErrUnparseable
		}
		offset = clock[2]
		if clock[3] != "" {
			offset = "+" + clock[3]
		}
		s = s[:i+1+len(clock[1])]
	}
	wall, err := parseCivil(s, separator)
	if err != nil {
		return 0, err
	}
	if offset != "" {
		delta, err := offsetSeconds(offset)
		if err != nil {
			return 0, err
		}
		return checkedMillis(wall.UnixMilli() - int64(delta)*1000)
	}
	if zone == ZoneUTC {
		return checkedMillis(wall.UnixMilli())
	}

	local := resolveWall(wall, instanceLocation(r.Instance))
	_, east := local.Zone()
	if local.Unix()+int64(east) != wall.Unix() {
		// No such wall-clock time during a forward transition.
		return 0, ErrUnparseable
	}
	return checkedMillis(local.UnixMilli())
}

// parseCivil validates the calendar fields independently of any zone.
func parseCivil(s, separator string) (time.Time, error) {
	if len(s) < 8 || len(s) > len("2006-01-02T15:04:05.123456789") {
		return time.Time{}, ErrUnparseable
	}
	layout := "2006-1-2"
	if s[4] == '/' {
		layout = "2006/1/2"
	}
	if separator != "" {
		layout += separator + "15:4:5"
	}
	t, err := time.Parse(layout, s)
	if err != nil || t.Year() == 0 {
		return time.Time{}, ErrUnparseable
	}
	return t, nil
}

// offsetSeconds takes a syntactically valid Z, ±hh, ±hhmm or ±hh:mm.
func offsetSeconds(zone string) (int, error) {
	if zone == "Z" {
		return 0, nil
	}
	h, _ := strconv.Atoi(zone[1:3])
	m := 0
	if len(zone) > 3 {
		m, _ = strconv.Atoi(zone[len(zone)-2:])
	}
	if h > 23 || m > 59 {
		return 0, ErrUnparseable
	}
	east := (h*60 + m) * 60
	if zone[0] == '-' {
		east = -east
	}
	return east, nil
}

// resolveWall maps civil fields held in UTC into loc. At a repeated time the
// earlier occurrence wins. At a gap it returns the first instant after the gap.
func resolveWall(wall time.Time, loc *time.Location) time.Time {
	// Sample before any IANA offset could place this wall time. Trying the
	// earlier offset first also finds the first midnight on a fall-back day.
	_, before := wall.Add(-48 * time.Hour).In(loc).Zone()
	t := wall.Add(-time.Duration(before) * time.Second).In(loc)
	_, after := t.Zone()
	if before == after {
		return t
	}
	start, _ := t.ZoneBounds()
	candidate := wall.Add(-time.Duration(after) * time.Second).In(loc)
	if candidate.Before(start) {
		return start
	}
	return candidate
}

// HasTime reports whether a start/end value identifies a time, including a
// numeric epoch. A date-only start selects the days read mode (SPEC 1.7).
func HasTime(s string) bool {
	if !strings.ContainsAny(s, " T") {
		_, err := decimalMillis(s, false)
		return err == nil
	}
	_, err := FromString(s, false, Rules{Space: ZoneUTC, T: ZoneUTC})
	return err == nil
}

// Day returns the half-open millisecond interval [from, to) of a calendar day
// in loc. The next civil date is computed before applying the zone to either
// boundary, so a day can be shorter or longer than 24 hours.
func Day(s string, loc *time.Location) (from, to int64, err error) {
	date, err := parseCivil(s, "")
	if err != nil {
		return 0, 0, err
	}
	loc = instanceLocation(loc)
	return resolveWall(date, loc).UnixMilli(), resolveWall(date.AddDate(0, 0, 1), loc).UnixMilli(), nil
}

// FormatMillis formats epoch milliseconds as YYYY-MM-DDTHH:mm:ss.sssZ (SPEC 1.2).
func FormatMillis(ms int64) string {
	return time.UnixMilli(ms).UTC().Format(wireLayout)
}
