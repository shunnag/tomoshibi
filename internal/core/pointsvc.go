// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import (
	"cmp"
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"slices"
	"time"

	"github.com/shunnag/tomoshibi/internal/compat/tsparse"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core/aggregate"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// DefaultSeriesN is the number of rows of a latest-mode read without n
// (the default chart n of SPEC 2.7).
const DefaultSeriesN = 300

// PointService implements Points for the native API: series reads and the
// CSV export. Owners and administrators only; charts on boards read
// through Boards.ChartData, which is authorised by board visibility.
type PointService struct {
	store    store.Store
	settings SettingsSource
	clock    Clock
	log      *slog.Logger
}

var _ Points = (*PointService)(nil)

// NewPoints returns the point service.
func NewPoints(st store.Store, settings SettingsSource, clock Clock, log *slog.Logger) *PointService {
	if log == nil {
		log = slog.Default()
	}
	return &PointService{store: st, settings: settings, clock: clock, log: log}
}

// managed loads a channel the actor manages.
func managed(ctx context.Context, st store.Store, a domain.Actor, ch int64) (domain.Channel, error) {
	c, err := st.Channels().Get(ctx, ch)
	if errors.Is(err, store.ErrNotFound) || err == nil && !canManageChannel(a, c) {
		return domain.Channel{}, ErrNotFound
	}
	return c, err
}

// Series returns rows, or aggregated buckets, of a channel the actor
// manages.
func (s *PointService) Series(ctx context.Context, a domain.Actor, q SeriesQuery) (Series, error) {
	c, err := managed(ctx, s.store, a, q.Channel)
	if err != nil {
		return Series{}, err
	}
	return readSeries(ctx, s.store, s.settings.Settings(), s.log, c, q, false)
}

// readSeries reads rows for q (newest first). Modes: latest (n, skip),
// day (date in the viewer zone), range (inclusive start/end); after_seq
// keeps only rows inserted after that sequence number (incremental
// polling); fields strips other values and drops rows left without any.
// LastSeq is the highest seq returned, or AfterSeq when nothing matched.
//
// With bucket_min and agg the selected rows are aggregated instead
// (SPEC 4.7): hidden rows are excluded, buckets are aligned to the clock
// of the viewer zone (tz, default the instance zone; DESIGN conflict 17)
// and returned oldest first without rows. Aggregation does not combine
// with after_seq: a bucket that grows cannot be merged incrementally, so
// clients read the window again.
func readSeries(ctx context.Context, st store.Store, set config.Snapshot, log *slog.Logger, c domain.Channel, q SeriesQuery, excludeHidden bool) (Series, error) {
	var bad []domain.FieldError
	add := func(field, code, msg string) {
		bad = append(bad, domain.FieldError{Field: field, Code: code, Message: msg})
	}
	aggregated := q.BucketMin != 0 || q.Agg != ""
	if aggregated {
		switch q.BucketMin {
		case 10, 15, 20, 30, 60:
		case 0:
			add("bucket_min", "required", "bucket_min goes with agg")
		default:
			add("bucket_min", "invalid", "10, 15, 20, 30 or 60")
		}
		switch q.Agg {
		case "average", "sum":
		case "":
			add("agg", "required", "agg goes with bucket_min")
		default:
			add("agg", "invalid", "average or sum")
		}
		if q.AfterSeq > 0 {
			add("after_seq", "invalid", "aggregated reads are not incremental; read the window again")
		}
		excludeHidden = true
	}
	loc := instanceZone(set, log)
	if q.TZ != "" {
		l, err := loadZone(q.TZ)
		if err != nil {
			add("tz", "invalid", "unknown IANA time zone")
		}
		loc = l
	}
	for _, f := range q.Fields {
		if f < 1 || f > 8 {
			add("fields", "invalid", "field numbers 1..8")
			break
		}
	}
	maxRows := int(set.Int(config.KeyReadMaxRows))
	maxRange := int(set.Int(config.KeyReadMaxRowsRange))
	pq := store.PointQuery{Channel: c.ID, From: math.MinInt64, To: math.MaxInt64, AfterSeq: max(q.AfterSeq, 0), ExcludeHidden: excludeHidden}
	mode := q.Mode
	if mode == "" {
		switch {
		case q.Date != "":
			mode = "day"
		case q.From != nil || q.To != nil:
			mode = "range"
		default:
			mode = "latest"
		}
	}
	switch mode {
	case "latest":
		n := q.N
		if n <= 0 {
			n = DefaultSeriesN
		}
		pq.Limit, pq.Skip = min(n, maxRows), max(q.Skip, 0)
	case "day":
		if loc == nil {
			break
		}
		from, to, err := tsparse.Day(q.Date, loc)
		if err != nil {
			add("date", "invalid", "a date YYYY-MM-DD")
			break
		}
		pq.From, pq.To, pq.Limit = from, to-1, maxRange
	case "range":
		if q.From != nil {
			pq.From = q.From.UnixMilli()
		}
		if q.To != nil {
			pq.To = q.To.UnixMilli()
		}
		if pq.From > pq.To {
			add("start", "invalid", "start is after end")
		}
		pq.Limit = maxRange
	default:
		add("mode", "invalid", "latest, day or range")
	}
	if len(bad) > 0 {
		return Series{}, &domain.InvalidError{Fields: bad}
	}
	if len(q.Fields) == 1 {
		pq.RequireField = q.Fields[0]
	}
	rows, err := st.Points().Query(ctx, pq)
	if err != nil {
		return Series{}, err
	}
	if len(q.Fields) > 1 {
		var keep uint8
		for _, f := range q.Fields {
			keep |= 1 << uint(f-1)
		}
		rows = slices.DeleteFunc(rows, func(p domain.Point) bool { return p.Has&keep == 0 })
		for i := range rows {
			rows[i].Has &= keep
		}
	} else if len(q.Fields) == 1 {
		for i := range rows {
			rows[i].Has &= 1 << uint(q.Fields[0]-1)
		}
	}
	last := pq.AfterSeq
	for _, p := range rows {
		last = max(last, p.Seq)
	}
	if aggregated {
		return Series{Buckets: buckets(rows, q.Fields, q.BucketMin, q.Agg, loc), LastSeq: last}, nil
	}
	return Series{Rows: rows, LastSeq: last}, nil
}

// buckets aggregates rows (any order) over fields (empty = all eight) and
// returns the buckets oldest first.
func buckets(rows []domain.Point, fields []int, bucketMin int, mode string, loc *time.Location) []Bucket {
	mask := uint8(0xff)
	if len(fields) > 0 {
		mask = 0
		for _, f := range fields {
			mask |= 1 << uint(f-1)
		}
	}
	agg := aggregate.Aggregate(rows, mask, bucketMin, mode, loc)
	slices.SortFunc(agg, func(a, b domain.Point) int { return cmp.Compare(a.Created, b.Created) })
	out := make([]Bucket, 0, len(agg))
	for _, p := range agg {
		b := Bucket{Start: time.UnixMilli(p.Created).UTC()}
		for i := range 8 {
			if v, ok := p.Value(i); ok {
				b.Values[i] = &v
			}
		}
		out = append(out, b)
	}
	return out
}

// ExportBounds parses the start and end of an export ("" = open end): a
// date alone covers whole days in the instance zone (local) or UTC.
func (s *PointService) ExportBounds(start, end string, local bool) (from, to *time.Time, err error) {
	loc := time.UTC
	if local {
		loc = instanceZone(s.settings.Settings(), s.log)
	}
	var bad []domain.FieldError
	parse := func(name, v string, isEnd bool) *time.Time {
		if v == "" {
			return nil
		}
		ms, err := ParseExportBound(v, loc, isEnd)
		if err != nil {
			bad = append(bad, domain.FieldError{Field: name, Code: "invalid", Message: "a date (YYYY-MM-DD) or an ISO 8601 date-time"})
			return nil
		}
		t := time.UnixMilli(ms)
		return &t
	}
	from, to = parse("start", start, false), parse("end", end, true)
	if from != nil && to != nil && from.After(*to) {
		bad = append(bad, domain.FieldError{Field: "start", Code: "invalid", Message: "start is after end"})
	}
	if len(bad) > 0 {
		return nil, nil, &domain.InvalidError{Fields: bad}
	}
	return from, to, nil
}

// ExportCSV streams the channel's CSV (SPEC 4.8) to w. The channel is
// checked before anything is written, so an error before the first byte
// can still be answered with a status.
func (s *PointService) ExportCSV(ctx context.Context, a domain.Actor, q ExportQuery, w io.Writer) error {
	c, err := s.ExportChannel(ctx, a, q.Channel)
	if err != nil {
		return err
	}
	return s.WriteExport(ctx, c, q, w)
}

// ExportChannel returns the channel to export when the actor may export it.
func (s *PointService) ExportChannel(ctx context.Context, a domain.Actor, ch int64) (domain.Channel, error) {
	return managed(ctx, s.store, a, ch)
}

// WriteExport writes the CSV of an already authorised channel.
func (s *PointService) WriteExport(ctx context.Context, c domain.Channel, q ExportQuery, w io.Writer) error {
	sq := store.ScanQuery{Channel: c.ID, From: math.MinInt64, To: math.MaxInt64}
	if q.From != nil {
		sq.From = q.From.UnixMilli()
	}
	if q.To != nil {
		sq.To = q.To.UnixMilli()
	}
	o := CSVOptions{UTC: !q.LocalTime, HideColumn: q.HideColumn, SpreadsheetSafe: q.SpreadsheetSafe}
	if q.LocalTime {
		o.Location = instanceZone(s.settings.Settings(), s.log)
	}
	return WriteCSV(ctx, s.store.Points(), c, sq, o, w)
}

// List is implemented by a later M2 work package.
func (s *PointService) List(context.Context, domain.Actor, PointsQuery) ([]domain.Point, error) {
	return nil, ErrNotImplemented
}

// DeleteAll is implemented by a later M2 work package.
func (s *PointService) DeleteAll(context.Context, domain.Actor, int64) error {
	return ErrNotImplemented
}
