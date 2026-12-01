// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package aggregate groups chart data into viewer-local time buckets (SPEC 4.7).
package aggregate

import (
	"maps"
	"math"
	"math/big"
	"slices"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
)

// Aggregate sums or averages the selected fields of visible points. Buckets
// are oldest first unless the input is newest first. A nil location uses UTC.
// An unsupported bucket size or mode disables aggregation and returns points.
func Aggregate(points []domain.Point, fields uint8, bucketMin int, mode string, loc *time.Location) []domain.Point {
	switch bucketMin {
	case 10, 15, 20, 30, 60:
	default:
		return points
	}
	if mode != "average" && mode != "sum" {
		return points
	}
	if loc == nil {
		loc = time.UTC
	}

	groups := make(map[int64][]*domain.Point)
	newestFirst := true
	for i := range points {
		p := &points[i]
		if i > 0 && p.Created > points[i-1].Created {
			newestFirst = false
		}
		if p.Hide == domain.HideTrue || p.Has&fields == 0 {
			continue
		}
		start := bucketStart(time.UnixMilli(p.Created).In(loc), bucketMin)
		groups[start] = append(groups[start], p)
	}

	starts := slices.Sorted(maps.Keys(groups))
	if newestFirst {
		slices.Reverse(starts)
	}
	result := make([]domain.Point, len(starts))
	for i, start := range starts {
		result[i] = aggregateBucket(start, groups[start], fields, mode)
	}
	return result
}

// Subtract the elapsed part of the wall-clock bucket from this particular
// instant. That preserves both occurrences of a repeated hour. If an offset
// change cuts through a bucket, its new portion starts at the transition.
func bucketStart(local time.Time, bucketMin int) int64 {
	elapsed := time.Duration(local.Minute()%bucketMin)*time.Minute +
		time.Duration(local.Second())*time.Second + time.Duration(local.Nanosecond())
	start := local.Add(-elapsed)
	_, offset := local.Zone()
	if _, startOffset := start.Zone(); startOffset != offset {
		start, _ = local.ZoneBounds()
	}
	return start.UnixMilli()
}

func aggregateBucket(start int64, rows []*domain.Point, fields uint8, mode string) domain.Point {
	point := domain.Point{Created: start}
	var counts [8]int
	for _, p := range rows {
		selected := p.Has & fields
		point.Has |= selected
		for i := range p.D {
			if selected&(1<<i) != 0 {
				point.D[i] += p.D[i]
				counts[i]++
			}
		}
	}
	for i, count := range counts {
		if math.IsInf(point.D[i], 0) {
			point.D[i] = overflowValue(rows, i, count, mode)
		} else if mode == "average" && count > 0 {
			point.D[i] /= float64(count)
		}
	}
	return point
}

// A partial sum of finite values can overflow even if the final result fits.
// Recompute only that field, rounding after the optional division.
func overflowValue(rows []*domain.Point, field, count int, mode string) float64 {
	var sum, term big.Rat
	for _, p := range rows {
		if v, ok := p.Value(field); ok {
			if term.SetFloat64(v) == nil {
				return v
			}
			sum.Add(&sum, &term)
		}
	}
	if mode == "average" {
		sum.Quo(&sum, term.SetInt64(int64(count)))
	}
	value, _ := sum.Float64()
	return value
}
