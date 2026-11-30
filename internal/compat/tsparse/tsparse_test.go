// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package tsparse

import (
	"testing"
	"time"
)

func tokyo(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestFromString(t *testing.T) {
	t.Skip("M1 W3c: not implemented yet")
	auto := RulesFor(tokyo(t), "auto", "utc")
	tests := []struct {
		in   string
		r    Rules
		want string // FormatMillis of the result; "" = ErrUnparseable
	}{
		{"2026-11-30 12:00:00", auto, "2026-11-30T03:00:00.000Z"},
		{"2026-11-30T12:00:00", auto, "2026-11-30T12:00:00.000Z"},
		{"2026-11-30T12:00:00", RulesFor(tokyo(t), "auto", "local"), "2026-11-30T03:00:00.000Z"},
		{"2026-11-30 12:00:00", RulesFor(tokyo(t), "utc", "utc"), "2026-11-30T12:00:00.000Z"},
		{"2026-11-30T12:00:00", RulesFor(tokyo(t), "local", "utc"), "2026-11-30T03:00:00.000Z"},
		{"2026-11-30T12:00:00+09:00", auto, "2026-11-30T03:00:00.000Z"},
		{"2026-11-30 12:34:56.123456+09:00", auto, "2026-11-30T03:34:56.123Z"},
		{"2026-11-30T03:00:00.1239Z", auto, "2026-11-30T03:00:00.123Z"},
		{"2026-11-30T00:00:00 09:00", auto, "2026-11-29T15:00:00.000Z"},
		{"2026/1/5 3:04:05", auto, "2026-01-04T18:04:05.000Z"},
		{"2026-11-30", auto, "2026-11-29T15:00:00.000Z"},
		{"2026-11-30T12:00:00 +0900", auto, "2026-11-30T03:00:00.000Z"},
		{"2026-11-30T12:00:00-05", auto, "2026-11-30T17:00:00.000Z"},
		{"1764471600000", auto, "2025-11-30T03:00:00.000Z"},
		{"yesterday", auto, ""},
		{"10000-01-01T00:00:00Z", auto, ""},
	}
	for _, tt := range tests {
		ms, err := FromString(tt.in, false, tt.r)
		got := ""
		if err == nil {
			got = FormatMillis(ms)
		}
		if got != tt.want {
			t.Errorf("FromString(%q) = %q (%v), want %q", tt.in, got, err, tt.want)
		}
	}
}

func TestFromNumber(t *testing.T) {
	t.Skip("M1 W3c: not implemented yet")
	tests := []struct {
		v       float64
		seconds bool
		want    int64
	}{
		{1764471600000, false, 1764471600000},
		{1764471600, true, 1764471600000},
		{5, false, 5},
		{1.9, false, 1},
		{-1, false, -1},
	}
	for _, tt := range tests {
		if got, err := FromNumber(tt.v, tt.seconds); err != nil || got != tt.want {
			t.Errorf("FromNumber(%v, %v) = %d, %v; want %d", tt.v, tt.seconds, got, err, tt.want)
		}
	}
}

func TestDay(t *testing.T) {
	t.Skip("M1 W3c: not implemented yet")
	from, to, err := Day("2026-12-1", tokyo(t))
	if err != nil || FormatMillis(from) != "2026-11-30T15:00:00.000Z" || FormatMillis(to) != "2026-12-01T14:59:59.999Z" {
		t.Fatalf("Day = %s..%s, %v", FormatMillis(from), FormatMillis(to), err)
	}
}
