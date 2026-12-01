// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package tsparse

import (
	"errors"
	"math"
	"testing"
	"time"
	_ "time/tzdata"
)

func location(t testing.TB, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func wantInstant(t *testing.T, input string, got int64, err error, want string) {
	t.Helper()
	expected, parseErr := time.Parse(time.RFC3339Nano, want)
	if parseErr != nil {
		t.Fatal(parseErr)
	}
	if err != nil || got != expected.UnixMilli() {
		t.Errorf("%q = %d, %v; want %s (%d)", input, got, err, want, expected.UnixMilli())
	}
}

func TestRulesFor(t *testing.T) {
	tokyo := location(t, "Asia/Tokyo")
	const local = "2026-11-30T03:00:00Z"
	const utc = "2026-11-30T12:00:00Z"
	for _, tt := range []struct {
		channel, option, space, iso string
	}{
		{"", "", local, utc},
		{"auto", "utc", local, utc},
		{"auto", "local", local, local},
		{"utc", "utc", utc, utc},
		{"utc", "local", utc, utc},
		{"local", "utc", local, local},
		{"local", "local", local, local},
	} {
		t.Run(tt.channel+"/"+tt.option, func(t *testing.T) {
			r := RulesFor(tokyo, tt.channel, tt.option)
			for _, bound := range []struct{ input, want string }{
				{"2026-11-30 12:00:00", tt.space},
				{"2026-11-30T12:00:00", tt.iso},
				{"2026-11-30T12:00:00Z", utc},
				{"2026-11-30 12:00:00+09:00", local},
			} {
				got, err := FromString(bound.input, false, r)
				wantInstant(t, bound.input, got, err, bound.want)
			}
		})
	}
}

func TestFromString(t *testing.T) {
	r := RulesFor(nil, "auto", "utc")
	for _, tt := range []struct{ input, want string }{
		{"2026-11-30T12:00:00+09:00", "2026-11-30T03:00:00Z"},
		{"2026-11-30 12:34:56.123456+09:00", "2026-11-30T03:34:56.123Z"},
		{"2026-11-30T03:00:00.1239Z", "2026-11-30T03:00:00.123Z"},
		{"2026-11-30T00:00:00 09:00", "2026-11-29T15:00:00Z"},
		{"2026-11-30T12:00:00 +0900", "2026-11-30T03:00:00Z"},
		{"2026-11-30T12:00:00-05", "2026-11-30T17:00:00Z"},
		{"2026-11-30 12:34:56.123999999-0330", "2026-11-30T16:04:56.123Z"},
		{"2026/1/5 3:04:05", "2026-01-04T18:04:05Z"},
		{"2026/1/5T3:4:5.1 Z", "2026-01-05T03:04:05.100Z"},
		{"2026-1-5 3:4:5.01Z", "2026-01-05T03:04:05.010Z"},
		{"2026-11-30", "2026-11-29T15:00:00Z"},
		{"2000-2-29T0:0:0", "2000-02-29T00:00:00Z"},
		{"1969-12-31 23:59:59.999999999Z", "1969-12-31T23:59:59.999Z"},
		{"0001-01-01T01:00:00+01", "0001-01-01T00:00:00Z"},
		{"9999-12-31T22:59:59.999999999-0100", "9999-12-31T23:59:59.999Z"},
	} {
		for _, seconds := range []bool{false, true} {
			got, err := FromString(tt.input, seconds, r)
			wantInstant(t, tt.input, got, err, tt.want)
		}
	}

	got, err := FromString("2026-11-30", false, RulesFor(r.Instance, "utc", "local"))
	wantInstant(t, "UTC channel date-only created", got, err, "2026-11-30T00:00:00Z")
}

func TestFromStringEpoch(t *testing.T) {
	for _, tt := range []struct {
		input   string
		seconds bool
		want    int64
	}{
		{"1764471600000", false, 1764471600000},
		{"0005", false, 5},
		{"+0000.005", true, 5},
		{"-0.9999", false, 0},
		{"-1.9999", false, -1},
		{"-0.00999", true, -9},
		{"1764471600.1239999999", true, 1764471600123},
		{"253402300799999.9999", false, 253402300799999},
		{"253402300799.99999999", true, 253402300799999},
		{"-62135596800", true, -62135596800000},
	} {
		got, err := FromString(tt.input, tt.seconds, Rules{})
		if err != nil || got != tt.want {
			t.Errorf("FromString(%q, %t) = %d, %v; want %d", tt.input, tt.seconds, got, err, tt.want)
		}
	}
}

func TestFromStringInvalid(t *testing.T) {
	for _, input := range []string{
		"", "yesterday", "null", "true", " 5", "5 ", "1e3", "NaN", "+Inf", "0x10",
		"1_000", "++1", ".", "1.", "1.22x", "18446744073709551616",
		"-62135596800001", "253402300800000", "0000-12-31", "10000-01-01",
		"2025-02-29", "1900-2-29", "2026-0-5", "2026-4-31", "2026-1/5",
		"26-1-5", "2026-001-5", "2026-01-01Z", "2026-1-1t01:02:03",
		"2026-1-1T24:00:00", "2026-1-1T23:60:00", "2026-1-1T23:59:60",
		"2026-1-1T12:34", "2026-1-1T0:0:0.", "2026-1-1T0:0:0,12",
		"2026-1-1T0:0:0.1234567890Z", "2026-1-1T0:0:0Zx", "2026-1-1T0:0:0+9",
		"2026-1-1T0:0:0+24:00", "2026-1-1T0:0:0-12:60", "2026-1-1T0:0:0 0900",
		"2026-1-1T0:0:0  Z", "2026-1-1T0:0:0 UTC", "2026-1-1T0:0:0Z\n",
		"0001-01-01 00:00:00+00:01", "9999-12-31T23:59:59-00:01",
	} {
		if _, err := FromString(input, false, Rules{}); !errors.Is(err, ErrUnparseable) {
			t.Errorf("FromString(%q) error = %v; want ErrUnparseable", input, err)
		}
	}
}

func TestFromNumber(t *testing.T) {
	for _, tt := range []struct {
		v       float64
		seconds bool
		want    int64
	}{
		{1764471600000, false, 1764471600000}, {1764471600, true, 1764471600000},
		{1764471600, false, 1764471600}, {0, false, 0}, {5, false, 5}, {10, false, 10},
		{1.9, false, 1}, {-1, false, -1}, {-1.9, false, -1}, {-0.999, false, 0},
		{1.001, true, 1001}, {-1.001, true, -1001}, {-0.0009, true, 0},
		{1764471600.1239, true, 1764471600123}, {math.SmallestNonzeroFloat64, true, 0},
		{-62135596800000, false, -62135596800000}, {253402300799999, false, 253402300799999},
	} {
		if got, err := FromNumber(tt.v, tt.seconds); err != nil || got != tt.want {
			t.Errorf("FromNumber(%v, %v) = %d, %v; want %d", tt.v, tt.seconds, got, err, tt.want)
		}
	}
	for _, seconds := range []bool{false, true} {
		scale := 1.0
		if seconds {
			scale = 1000
		}
		for _, v := range []float64{
			math.NaN(), math.Inf(1), math.Inf(-1), math.MaxFloat64, -math.MaxFloat64,
			-62135596800001 / scale, 253402300800000 / scale,
		} {
			if _, err := FromNumber(v, seconds); !errors.Is(err, ErrUnparseable) {
				t.Errorf("FromNumber(%v, %v) error = %v; want ErrUnparseable", v, seconds, err)
			}
		}
	}
}

func TestLocalClockChange(t *testing.T) {
	r := RulesFor(location(t, "America/New_York"), "local", "utc")
	for _, tt := range []struct{ input, want string }{
		{"2024-07-01T12:00:00", "2024-07-01T16:00:00Z"},
		{"2024-01-01 12:00:00", "2024-01-01T17:00:00Z"},
		{"2024-11-03 01:30:00.4567", "2024-11-03T05:30:00.456Z"},
		{"2024-03-10 02:30:00-05:00", "2024-03-10T07:30:00Z"},
	} {
		got, err := FromString(tt.input, false, r)
		wantInstant(t, tt.input, got, err, tt.want)
	}
	if _, err := FromString("2024-03-10 02:30:00", false, r); !errors.Is(err, ErrUnparseable) {
		t.Errorf("nonexistent local time: got %v; want ErrUnparseable", err)
	}
}

func TestDay(t *testing.T) {
	for _, tt := range []struct{ date, zone, start, end string }{
		{"2026-12-1", "Asia/Tokyo", "2026-11-30T15:00:00Z", "2026-12-01T15:00:00Z"},
		{"2000-2-29", "UTC", "2000-02-29T00:00:00Z", "2000-03-01T00:00:00Z"},
		{"2024-3-10", "America/New_York", "2024-03-10T05:00:00Z", "2024-03-11T04:00:00Z"},
		{"2024-11-3", "America/New_York", "2024-11-03T04:00:00Z", "2024-11-04T05:00:00Z"},
		// A skipped midnight, a repeated midnight, and a skipped calendar day.
		{"2018-11-3", "America/Sao_Paulo", "2018-11-03T03:00:00Z", "2018-11-04T03:00:00Z"},
		{"2018-11-4", "America/Sao_Paulo", "2018-11-04T03:00:00Z", "2018-11-05T02:00:00Z"},
		{"2020-11-1", "America/Havana", "2020-11-01T04:00:00Z", "2020-11-02T05:00:00Z"},
		{"2011-12-30", "Pacific/Apia", "2011-12-30T10:00:00Z", "2011-12-30T10:00:00Z"},
	} {
		from, to, err := Day(tt.date, location(t, tt.zone))
		wantInstant(t, tt.date+" start", from, err, tt.start)
		wantInstant(t, tt.date+" exclusive end", to, err, tt.end)
	}
	for _, input := range []string{"", "0000-1-1", "2026-2-29", "2026-1-1 0:0:0", "5"} {
		if _, _, err := Day(input, time.UTC); !errors.Is(err, ErrUnparseable) {
			t.Errorf("Day(%q) error = %v; want ErrUnparseable", input, err)
		}
	}
	from, to, err := Day("9999-12-31", time.UTC)
	if err != nil || from != 253402214400000 || to != 253402300800000 {
		t.Errorf("last day = [%d, %d), %v", from, to, err)
	}
}

func TestHasTime(t *testing.T) {
	for _, tt := range []struct {
		s    string
		want bool
	}{
		{"2026-1-5", false}, {"2026/01/05", false}, {"", false}, {"garbage T", false},
		{"5", true}, {"-0.12", true}, {"1764471600000", true},
		{"2026/1/5 0:0:0", true}, {"2026-1-5T00:00:00", true},
		{"2026-01-05T00:00:00.000Z", true}, {"2026-1-5 0:0:0 09:00", true},
	} {
		if got := HasTime(tt.s); got != tt.want {
			t.Errorf("HasTime(%q) = %t; want %t", tt.s, got, tt.want)
		}
	}
}

func TestFormatMillis(t *testing.T) {
	for _, tt := range []struct {
		ms   int64
		want string
	}{
		{-62135596800000, "0001-01-01T00:00:00.000Z"},
		{time.Date(99, 2, 3, 4, 5, 6, 7000000, time.UTC).UnixMilli(), "0099-02-03T04:05:06.007Z"},
		{-1, "1969-12-31T23:59:59.999Z"},
		{0, "1970-01-01T00:00:00.000Z"},
		{5, "1970-01-01T00:00:00.005Z"},
		{1764471600000, "2025-11-30T03:00:00.000Z"},
		{253402300799999, "9999-12-31T23:59:59.999Z"},
	} {
		if got := FormatMillis(tt.ms); got != tt.want {
			t.Errorf("FormatMillis(%d) = %q; want %q", tt.ms, got, tt.want)
		}
	}
}

func FuzzFromString(f *testing.F) {
	r := RulesFor(location(f, "America/New_York"), "auto", "utc")
	for _, seed := range []string{
		"", "yesterday", "-1.9999", "1764471600000", "2026/1/5 3:4:5",
		"2026-11-30 12:34:56.123456789+09:00", "2026-11-30T12:00:00 09:00",
		"0001-01-01T00:00:00.000Z", "9999-12-31T23:59:59.999Z", "2024-11-03",
	} {
		f.Add(seed, false)
		f.Add(seed, true)
	}
	f.Fuzz(func(t *testing.T, s string, seconds bool) {
		ms, err := FromString(s, seconds, r)
		if err != nil {
			if !errors.Is(err, ErrUnparseable) {
				t.Fatalf("unexpected parse error: %v", err)
			}
			return
		}
		wire := FormatMillis(ms)
		if len(wire) != len("2006-01-02T15:04:05.000Z") {
			t.Fatalf("wrong wire length: %q", wire)
		}
		instant, err := time.Parse(time.RFC3339Nano, wire)
		if err != nil || instant.Year() < 1 || instant.UnixMilli() != ms {
			t.Fatalf("wire %q does not represent %d: %v", wire, ms, err)
		}
		if roundTrip, err := FromString(wire, !seconds, r); err != nil || roundTrip != ms {
			t.Fatalf("FromString(%q) = %d, %v; want %d", wire, roundTrip, err, ms)
		}
	})
}
