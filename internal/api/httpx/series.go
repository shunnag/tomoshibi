// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package httpx

import (
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
)

// PointJSON is components/schemas/Point.
type PointJSON struct {
	TS       int64              `json:"ts"`
	Seq      int64              `json:"seq"`
	Created  string             `json:"created"`
	Values   map[string]float64 `json:"values"`
	Location *[2]float64        `json:"location,omitempty"`
	Comment  string             `json:"comment,omitempty"`
	Hidden   *bool              `json:"hidden,omitempty"`
}

// PointOf encodes a row; values that JSON cannot carry are left out.
func PointOf(p domain.Point) PointJSON {
	out := PointJSON{TS: p.Created, Seq: p.Seq, Created: TimeMs(p.Created), Values: map[string]float64{}, Comment: p.Cmnt}
	for i := 0; i < 8; i++ {
		if v, ok := p.Value(i); ok && !math.IsNaN(v) && !math.IsInf(v, 0) {
			out.Values["d"+strconv.Itoa(i+1)] = v
		}
	}
	if p.HasLoc {
		out.Location = &[2]float64{p.Lng, p.Lat}
	}
	switch p.Hide {
	case domain.HideTrue, domain.HideFalse:
		hidden := p.Hide == domain.HideTrue
		out.Hidden = &hidden
	}
	return out
}

// BucketJSON is one member of components/schemas/Series.buckets.
type BucketJSON struct {
	TS     int64               `json:"ts"`
	Start  string              `json:"start"`
	Values map[string]*float64 `json:"values"`
}

// BucketsOf encodes aggregation buckets (nil when there are none). Fields
// without rows in a bucket are absent; a value JSON cannot carry is null.
func BucketsOf(bs []core.Bucket) []BucketJSON {
	if bs == nil {
		return nil
	}
	out := make([]BucketJSON, 0, len(bs))
	for _, b := range bs {
		j := BucketJSON{TS: b.Start.UnixMilli(), Start: Time(b.Start), Values: map[string]*float64{}}
		for i, v := range b.Values {
			if v == nil {
				continue
			}
			x := *v
			if math.IsNaN(x) || math.IsInf(x, 0) {
				j.Values["d"+strconv.Itoa(i+1)] = nil
				continue
			}
			j.Values["d"+strconv.Itoa(i+1)] = &x
		}
		out = append(out, j)
	}
	return out
}

// SeriesJSON is components/schemas/Series.
type SeriesJSON struct {
	Rows       []PointJSON        `json:"rows"`
	Buckets    []BucketJSON       `json:"buckets,omitempty"`
	LastSeq    int64              `json:"lastSeq"`
	Thresholds map[string]float64 `json:"thresholds,omitempty"`
	Location   *[2]float64        `json:"location,omitempty"`
	Photo      string             `json:"photo,omitempty"`
}

// SeriesOf encodes a series read.
func SeriesOf(s core.Series) SeriesJSON {
	out := SeriesJSON{Rows: make([]PointJSON, 0, len(s.Rows)), Buckets: BucketsOf(s.Buckets), LastSeq: s.LastSeq,
		Thresholds: s.Thresholds, Location: s.Location, Photo: s.Photo}
	for _, p := range s.Rows {
		out.Rows = append(out.Rows, PointOf(p))
	}
	return out
}

// ParseSeriesQuery reads the query parameters of a series read (mode, n,
// skip, date, start, end, after_seq, fields, bucket_min, agg, tz). Shape
// errors are reported here; value rules by the service.
func ParseSeriesQuery(r *http.Request) (core.SeriesQuery, error) {
	q := r.URL.Query()
	var bad []domain.FieldError
	intParam := func(name string, min, max int64) int64 {
		s := q.Get(name)
		if s == "" {
			return 0
		}
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil || v < min || v > max {
			bad = append(bad, domain.FieldError{Field: name, Code: "invalid", Message: "an integer of at least " + strconv.FormatInt(min, 10)})
			return 0
		}
		return v
	}
	timeParam := func(name string) *time.Time {
		s := q.Get(name)
		if s == "" {
			return nil
		}
		t, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			bad = append(bad, domain.FieldError{Field: name, Code: "invalid", Message: "an RFC 3339 date-time"})
			return nil
		}
		return &t
	}
	out := core.SeriesQuery{Mode: q.Get("mode"), Date: q.Get("date"), TZ: q.Get("tz"), Agg: q.Get("agg"),
		N: int(intParam("n", 1, math.MaxInt32)), Skip: int(intParam("skip", 0, math.MaxInt32)),
		AfterSeq: intParam("after_seq", 0, math.MaxInt64), BucketMin: int(intParam("bucket_min", 1, math.MaxInt32)),
		From: timeParam("start"), To: timeParam("end")}
	if f := q.Get("fields"); f != "" {
		for _, part := range strings.Split(f, ",") {
			n, err := strconv.Atoi(part)
			if err != nil || n < 1 || n > 8 {
				bad = append(bad, domain.FieldError{Field: "fields", Code: "invalid", Message: "comma-separated field numbers 1..8"})
				break
			}
			out.Fields = append(out.Fields, n)
		}
	}
	if len(bad) > 0 {
		return out, &domain.InvalidError{Fields: bad}
	}
	return out, nil
}
