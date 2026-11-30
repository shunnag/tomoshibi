// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import (
	"strings"
	"testing"
	_ "time/tzdata"
)

// manyZones are canonical IANA names, more than the zone cache holds.
var manyZones = []string{
	"Africa/Abidjan", "Africa/Accra", "Africa/Algiers", "Africa/Cairo", "Africa/Casablanca", "Africa/Johannesburg",
	"Africa/Lagos", "Africa/Nairobi", "Africa/Tunis", "America/Anchorage", "America/Argentina/Buenos_Aires",
	"America/Bogota", "America/Caracas", "America/Chicago", "America/Denver", "America/Halifax", "America/Havana",
	"America/Lima", "America/Los_Angeles", "America/Mexico_City", "America/New_York", "America/Phoenix",
	"America/Port-au-Prince", "America/Santiago", "America/Sao_Paulo", "America/St_Johns", "America/Toronto",
	"America/Vancouver", "Asia/Almaty", "Asia/Baghdad", "Asia/Bangkok", "Asia/Dhaka", "Asia/Dubai",
	"Asia/Ho_Chi_Minh", "Asia/Hong_Kong", "Asia/Jakarta", "Asia/Jerusalem", "Asia/Kabul", "Asia/Karachi",
	"Asia/Kathmandu", "Asia/Kolkata", "Asia/Manila", "Asia/Riyadh", "Asia/Seoul", "Asia/Shanghai",
	"Asia/Singapore", "Asia/Taipei", "Asia/Tehran", "Asia/Tokyo", "Asia/Yangon", "Atlantic/Azores",
	"Atlantic/Reykjavik", "Australia/Adelaide", "Australia/Brisbane", "Australia/Darwin", "Australia/Perth",
	"Australia/Sydney", "Europe/Amsterdam", "Europe/Athens", "Europe/Berlin", "Europe/Dublin", "Europe/Helsinki",
	"Europe/Istanbul", "Europe/Lisbon", "Europe/London", "Europe/Madrid", "Europe/Moscow", "Europe/Paris",
	"Europe/Rome", "Europe/Stockholm", "Europe/Warsaw", "Europe/Zurich", "Pacific/Auckland", "Pacific/Chatham",
	"Pacific/Honolulu", "Pacific/Kiritimati", "Etc/GMT+5", "Etc/GMT-14", "UTC",
}

// TestLoadZoneCanonical: only canonical IANA names load. Spellings that
// the file system resolves to the same zone (dot segments, doubled or
// trailing slashes, other letter case) are refused, so that a viewer's
// tz parameter cannot mint new cache entries (security review: time-zone
// cache growth).
func TestLoadZoneCanonical(t *testing.T) {
	for _, name := range []string{"Asia/Tokyo", "America/New_York", "America/Argentina/Buenos_Aires",
		"America/Port-au-Prince", "Etc/GMT+5", "Etc/GMT-14", "UTC", "Japan"} {
		if _, err := loadZone(name); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
	for _, name := range []string{"America/./New_York", "America//New_York", "America/New_York/", "/Asia/Tokyo",
		"./Asia/Tokyo", "Asia/../Asia/Tokyo", "asia/tokyo", "ASIA/TOKYO", "Asia/TOKYO", "asia/Tokyo", "utc",
		"Asia/Tokyo\x00", "Asia/Tokyo ", " Asia/Tokyo", "Asia\\Tokyo", "Local", "", strings.Repeat("A/", 40) + "Tokyo"} {
		if loc, err := loadZone(name); err == nil {
			t.Errorf("%q loaded as %v", name, loc)
		}
	}
}

// TestZoneCacheBounded: however many distinct zones are read, the cache
// keeps at most zoneCacheMax of them, and a zone read again is served.
func TestZoneCacheBounded(t *testing.T) {
	for _, name := range manyZones {
		if _, err := loadZone(name); err != nil {
			t.Fatalf("%q: %v", name, err)
		}
	}
	if n := zones.len(); n > zoneCacheMax {
		t.Fatalf("zone cache holds %d entries", n)
	}
	for _, name := range manyZones[:3] {
		if loc, err := loadZone(name); err != nil || loc.String() != name {
			t.Fatalf("%q again: %v %v", name, loc, err)
		}
	}
}
