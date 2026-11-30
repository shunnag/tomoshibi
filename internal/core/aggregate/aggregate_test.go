// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package aggregate

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
)

func TestAggregate(t *testing.T) {
	const minute = 60_000
	points := []domain.Point{
		{Created: -1, Has: 0x80, D: [8]float64{7: -4}},
		{Created: 0, Has: 0x83, D: [8]float64{6, 100, 7: 0}, HasLoc: true, Lat: 35, Lng: 139, Cmnt: "first"},
		{Created: 0, Has: 0x01, D: [8]float64{-2, 7: 70}, Hide: domain.HideFalse},
		{Created: 10*minute - 1, Has: 0x80, D: [8]float64{7: 8}},
		{Created: 10 * minute, Has: 0x81, D: [8]float64{100, 7: 100}, Hide: domain.HideTrue},
		{Created: 20 * minute, Has: 0x02, D: [8]float64{1: 50}},
	}
	older := domain.Point{Created: -10 * minute, Has: 0x80, D: [8]float64{7: -4}}
	sum := domain.Point{Created: 0, Has: 0x81, D: [8]float64{4, 7: 8}}
	avg := domain.Point{Created: 0, Has: 0x81, D: [8]float64{2, 7: 4}}
	reversed := slices.Clone(points)
	slices.Reverse(reversed)
	for _, tc := range []struct {
		name   string
		points []domain.Point
		fields uint8
		mode   string
		want   []domain.Point
	}{
		{"sparse sum", points, 0x81, "sum", []domain.Point{older, sum}},
		{"sparse average", points, 0x81, "average", []domain.Point{older, avg}},
		{"newest first", reversed, 0x81, "average", []domain.Point{avg, older}},
		{"unordered", []domain.Point{points[1], points[0], points[2], points[3]}, 0x81, "sum", []domain.Point{older, sum}},
		{"no selected fields", points, 0, "sum", nil},
		{"no matching rows", points, 0x04, "average", nil},
		{"empty input", nil, 0xff, "average", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := slices.Clone(tc.points)
			got := Aggregate(tc.points, tc.fields, 10, tc.mode, nil)
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
			if !slices.Equal(tc.points, before) {
				t.Error("Aggregate modified its input")
			}
		})
	}
}

func TestLocalBucketWidths(t *testing.T) {
	loc := time.FixedZone("UTC+05:45", (5*60+45)*60)
	at := func(day, hour, min, sec, ms int) int64 {
		return time.Date(1969, 12, day, hour, min, sec, ms*1_000_000, loc).UnixMilli()
	}
	points := []domain.Point{
		{Created: at(30, 23, 37, 59, 999), Has: 1},
		{Created: at(31, 0, 0, 0, 0), Has: 1},
	}
	for _, tc := range []struct{ width, minute int }{{10, 30}, {15, 30}, {20, 20}, {30, 30}, {60, 0}} {
		want := []domain.Point{{Created: at(30, 23, tc.minute, 0, 0), Has: 1}, points[1]}
		if got := Aggregate(points, 1, tc.width, "sum", loc); !slices.Equal(got, want) {
			t.Errorf("width %d: got %+v, want %+v", tc.width, got, want)
		}
	}
}

func TestDSTBuckets(t *testing.T) {
	for _, tc := range []struct {
		name, zone string
		samples    []string
		starts     []string
	}{
		{"repeated hour", "America/New_York",
			[]string{"2024-11-03T01:40:00-04:00", "2024-11-03T01:40:00-05:00"},
			[]string{"2024-11-03T01:00:00-04:00", "2024-11-03T01:00:00-05:00"}},
		{"missing hour", "America/New_York",
			[]string{"2024-03-10T01:59:59-05:00", "2024-03-10T03:00:00-04:00"},
			[]string{"2024-03-10T01:00:00-05:00", "2024-03-10T03:00:00-04:00"}},
		{"repeated half hour", "Australia/Lord_Howe",
			[]string{"2024-04-07T01:45:00+11:00", "2024-04-07T01:45:00+10:30"},
			[]string{"2024-04-07T01:00:00+11:00", "2024-04-07T01:30:00+10:30"}},
		{"missing half hour", "Australia/Lord_Howe",
			[]string{"2024-10-06T01:59:59+10:30", "2024-10-06T02:31:00+11:00"},
			[]string{"2024-10-06T01:00:00+10:30", "2024-10-06T02:30:00+11:00"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loc, err := time.LoadLocation(tc.zone)
			if err != nil {
				t.Fatal(err)
			}
			asPoints := func(stamps []string) []domain.Point {
				var rows []domain.Point
				for i, stamp := range stamps {
					at, err := time.Parse(time.RFC3339, stamp)
					if err != nil {
						t.Fatal(err)
					}
					rows = append(rows, domain.Point{Created: at.UnixMilli(), Has: 1, D: [8]float64{float64(i + 1)}})
				}
				return rows
			}
			got := Aggregate(asPoints(tc.samples), 1, 60, "sum", loc)
			if want := asPoints(tc.starts); !slices.Equal(got, want) {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestIntermediateOverflow(t *testing.T) {
	const max = math.MaxFloat64
	for _, tc := range []struct {
		mode   string
		values []float64
		want   float64
	}{
		{"average", []float64{max, max}, max},
		{"sum", []float64{-max, -max, max}, -max},
	} {
		var points []domain.Point
		for _, v := range tc.values {
			points = append(points, domain.Point{Has: 1, D: [8]float64{v}})
		}
		want := []domain.Point{{Has: 1, D: [8]float64{tc.want}}}
		if got := Aggregate(points, 1, 10, tc.mode, time.UTC); !slices.Equal(got, want) {
			t.Errorf("%s: got %+v, want %+v", tc.mode, got, want)
		}
	}
}

// The only text option Aggregate parses is the chart's aggregation mode.
func FuzzAggregateOptions(f *testing.F) {
	f.Add("average", 10)
	f.Add("sum", 60)
	f.Add("sum", 7)
	f.Add("", 10)
	f.Add("Average", 15)
	f.Add("sum\x00", 30)
	f.Fuzz(func(t *testing.T, mode string, width int) {
		points := []domain.Point{
			{Created: 1, Has: 1, D: [8]float64{2}, Cmnt: "raw"},
			{Created: 2, Has: 1, D: [8]float64{4}},
			{Created: 3, Has: 1, D: [8]float64{9}, Hide: domain.HideTrue},
		}
		raw := slices.Clone(points)
		got := Aggregate(points, 1, width, mode, time.UTC)
		if !slices.Contains([]int{10, 15, 20, 30, 60}, width) || (mode != "average" && mode != "sum") {
			if !slices.Equal(got, raw) || &got[0] != &points[0] {
				t.Fatalf("disabled aggregation returned %+v", got)
			}
			return
		}
		value := 6.0
		if mode == "average" {
			value = 3
		}
		want := []domain.Point{{Has: 1, D: [8]float64{value}}}
		if !slices.Equal(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})
}
