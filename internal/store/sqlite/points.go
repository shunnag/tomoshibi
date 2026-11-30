// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

type points struct{ d *DB }

const pointCols = "ch, ts, seq, rcv, d1, d2, d3, d4, d5, d6, d7, d8, lat, lng, cmnt, hide, batch"

const insertPointSQL = "INSERT INTO points(" + pointCols + ") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"

// pointArgs returns the column values of p in pointCols order.
func pointArgs(p *domain.Point) []any {
	args := make([]any, 0, 17)
	args = append(args, p.Channel, p.Created, p.Seq, p.Received)
	for i := 0; i < 8; i++ {
		if v, ok := p.Value(i); ok {
			args = append(args, v)
		} else {
			args = append(args, nil)
		}
	}
	if p.HasLoc {
		args = append(args, p.Lat, p.Lng)
	} else {
		args = append(args, nil, nil)
	}
	if p.Cmnt != "" {
		args = append(args, p.Cmnt)
	} else {
		args = append(args, nil)
	}
	switch p.Hide {
	case domain.HideTrue:
		args = append(args, 1)
	case domain.HideFalse:
		args = append(args, 0)
	default:
		args = append(args, nil)
	}
	return append(args, nullID(p.Batch))
}

// pointRow is the scan target of one points row.
type pointRow struct {
	ch, ts, seq, rcv int64
	d                [8]sql.NullFloat64
	lat, lng         sql.NullFloat64
	cmnt             sql.NullString
	hide, batch      sql.NullInt64
}

func (r *pointRow) dest() []any {
	return []any{&r.ch, &r.ts, &r.seq, &r.rcv, &r.d[0], &r.d[1], &r.d[2], &r.d[3], &r.d[4], &r.d[5], &r.d[6], &r.d[7],
		&r.lat, &r.lng, &r.cmnt, &r.hide, &r.batch}
}

func (r *pointRow) point() domain.Point {
	p := domain.Point{Channel: r.ch, Created: r.ts, Seq: r.seq, Received: r.rcv, Cmnt: r.cmnt.String, Batch: r.batch.Int64}
	for i := range r.d {
		if r.d[i].Valid {
			p.SetValue(i, r.d[i].Float64)
		}
	}
	if r.lat.Valid && r.lng.Valid {
		p.HasLoc, p.Lat, p.Lng = true, r.lat.Float64, r.lng.Float64
	}
	if r.hide.Valid {
		p.Hide = domain.HideFalse
		if r.hide.Int64 != 0 {
			p.Hide = domain.HideTrue
		}
	}
	return p
}

// Ingest implements store.Points (SPEC 1.3-1.6).
func (p points) Ingest(ctx context.Context, b store.IngestBatch) (store.IngestOutcome, error) {
	var out store.IngestOutcome
	err := p.d.write(ctx, len(b.Points), func(ctx context.Context, tx *sql.Tx) error {
		out = store.IngestOutcome{}
		var lastpost, count int64
		var day string
		err := tx.QueryRowContext(ctx, "SELECT lastpost, day, day_count FROM channel_state WHERE ch = ?", b.Channel).
			Scan(&lastpost, &day, &count)
		if err != nil {
			return notFound(err)
		}
		if day != b.Day {
			count = 0 // a new instance-zone day (C-16)
		}
		out.DayCount = count
		if b.MinIntervalMs > 0 && lastpost != 0 && b.Now-lastpost < b.MinIntervalMs {
			out.TooFast = true
			return nil
		}
		allowed := len(b.Points)
		if b.DailyCap > 0 {
			room := b.DailyCap - count
			if room < 0 {
				room = 0
			}
			if int64(allowed) > room {
				allowed = int(room)
			}
		}
		out.Stored, out.Dropped = allowed, len(b.Points)-allowed
		out.CapReached = out.Dropped > 0
		if allowed == 0 {
			if b.BadCreated > 0 {
				_, err := tx.ExecContext(ctx, "UPDATE channel_state SET bad_created = bad_created + ? WHERE ch = ?", b.BadCreated, b.Channel)
				return err
			}
			return nil
		}
		seq, err := p.d.nextSeq(ctx, tx, allowed)
		if err != nil {
			return err
		}
		stmt, err := tx.PrepareContext(ctx, insertPointSQL)
		if err != nil {
			return err
		}
		defer func() { _ = stmt.Close() }()
		var last domain.Point
		for i := 0; i < allowed; i++ {
			pt := b.Points[i]
			pt.Channel, pt.Seq, pt.Received, pt.Batch = b.Channel, seq+int64(i), b.Now, 0
			if _, err := stmt.ExecContext(ctx, pointArgs(&pt)...); err != nil {
				return err
			}
			last = pt
		}
		lastJSON, err := json.Marshal(last)
		if err != nil {
			return err
		}
		out.DayCount = count + int64(allowed)
		_, err = tx.ExecContext(ctx, `UPDATE channel_state SET lastpost = ?, last_point = ?, day = ?, day_count = ?,
			bad_created = bad_created + ? WHERE ch = ?`, b.Now, string(lastJSON), b.Day, out.DayCount, b.BadCreated, b.Channel)
		return err
	})
	return out, err
}

// Query implements store.Points: newest first (created DESC, seq DESC).
func (p points) Query(ctx context.Context, q store.PointQuery) ([]domain.Point, error) {
	out := make([]domain.Point, 0, min(max(q.Limit, 16), 4096))
	err := p.Each(ctx, q, func(pt domain.Point) error {
		out = append(out, pt)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Each implements store.Points: the rows of Query, streamed.
func (p points) Each(ctx context.Context, q store.PointQuery, fn func(domain.Point) error) error {
	var sb strings.Builder
	sb.WriteString("SELECT " + pointCols + " FROM points WHERE ch = ? AND ts >= ? AND ts <= ?")
	args := []any{q.Channel, q.From, q.To}
	filters(&sb, &args, q.AfterSeq, q.ExcludeHidden, q.RequireField)
	sb.WriteString(" ORDER BY ts DESC, seq DESC")
	switch {
	case q.Limit > 0:
		sb.WriteString(" LIMIT " + strconv.Itoa(q.Limit))
	case q.Skip > 0:
		sb.WriteString(" LIMIT -1")
	}
	if q.Skip > 0 {
		sb.WriteString(" OFFSET " + strconv.Itoa(q.Skip))
	}
	rows, err := p.d.db.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	var r pointRow
	dest := r.dest()
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return err
		}
		if err := fn(r.point()); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return ctx.Err()
}

func filters(sb *strings.Builder, args *[]any, afterSeq int64, excludeHidden bool, field int) {
	if afterSeq > 0 {
		sb.WriteString(" AND seq > ?")
		*args = append(*args, afterSeq)
	}
	if excludeHidden {
		sb.WriteString(" AND (hide IS NULL OR hide = 0)")
	}
	if field >= 1 && field <= 8 {
		sb.WriteString(" AND d" + strconv.Itoa(field) + " IS NOT NULL")
	}
}

// Scan implements store.Points: oldest first (created ASC, seq ASC).
func (p points) Scan(ctx context.Context, q store.ScanQuery, fn func(domain.Point) error) error {
	var sb strings.Builder
	sb.WriteString("SELECT " + pointCols + " FROM points WHERE ch = ? AND ts >= ? AND ts <= ?")
	args := []any{q.Channel, q.From, q.To}
	filters(&sb, &args, 0, q.ExcludeHidden, 0)
	sb.WriteString(" ORDER BY ts ASC, seq ASC")
	rows, err := p.d.db.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	var r pointRow
	dest := r.dest()
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return err
		}
		if err := fn(r.point()); err != nil {
			return err
		}
	}
	return rows.Err()
}

// Annotate implements store.Points: the earliest-inserted point at created.
func (p points) Annotate(ctx context.Context, ch, created int64, a store.Annotation) (bool, error) {
	var found bool
	err := p.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		found = false
		var seq int64
		err := tx.QueryRowContext(ctx, "SELECT seq FROM points WHERE ch = ? AND ts = ? ORDER BY seq LIMIT 1", ch, created).Scan(&seq)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		return annotate(ctx, tx, ch, created, seq, a)
	})
	return found, err
}

// AnnotateRow implements store.Points.
func (p points) AnnotateRow(ctx context.Context, ch, created, seq int64, a store.Annotation) (bool, error) {
	var found bool
	err := p.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		found = false
		var one int
		err := tx.QueryRowContext(ctx, "SELECT 1 FROM points WHERE ch = ? AND ts = ? AND seq = ?", ch, created, seq).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		return annotate(ctx, tx, ch, created, seq, a)
	})
	return found, err
}

// annotate updates one row and, when that row is the channel's "lastdata",
// its stored copy.
func annotate(ctx context.Context, tx *sql.Tx, ch, created, seq int64, a store.Annotation) error {
	if a.Cmnt == nil && a.Hide == nil {
		return nil
	}
	var set []string
	var args []any
	if a.Cmnt != nil {
		set = append(set, "cmnt = ?")
		if *a.Cmnt == "" {
			args = append(args, nil)
		} else {
			args = append(args, *a.Cmnt)
		}
	}
	if a.Hide != nil {
		set = append(set, "hide = ?")
		args = append(args, b2i(*a.Hide))
	}
	args = append(args, ch, created, seq)
	if _, err := tx.ExecContext(ctx, "UPDATE points SET "+strings.Join(set, ", ")+" WHERE ch = ? AND ts = ? AND seq = ?", args...); err != nil {
		return err
	}
	var last sql.NullString
	if err := tx.QueryRowContext(ctx, "SELECT last_point FROM channel_state WHERE ch = ?", ch).Scan(&last); err != nil {
		return notFound(err)
	}
	if !last.Valid {
		return nil
	}
	var lp domain.Point
	if err := json.Unmarshal([]byte(last.String), &lp); err != nil {
		return fmt.Errorf("sqlite: channel_state.last_point: %w", err)
	}
	if lp.Seq != seq {
		return nil
	}
	if a.Cmnt != nil {
		lp.Cmnt = *a.Cmnt
	}
	if a.Hide != nil {
		lp.Hide = domain.HideFalse
		if *a.Hide {
			lp.Hide = domain.HideTrue
		}
	}
	b, err := json.Marshal(lp)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE channel_state SET last_point = ? WHERE ch = ?", string(b), ch)
	return err
}

// DeleteAll implements store.Points (SPEC 1.10): LastPost and the day
// counter are kept.
func (p points) DeleteAll(ctx context.Context, ch int64) (int64, error) {
	var n int64
	err := p.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM points WHERE ch = ?", ch)
		if err != nil {
			return err
		}
		if n, err = res.RowsAffected(); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE channel_state SET last_point = NULL WHERE ch = ?", ch)
		return err
	})
	return n, err
}

// Prune implements store.Points (SPEC 2.5). Each batch is its own write so
// that ingest keeps flowing while a large channel is pruned. Channel 0
// prunes every channel.
func (p points) Prune(ctx context.Context, r store.PruneRequest) (int64, error) {
	size := r.BatchSize
	if size <= 0 {
		size = 10_000
	}
	where := "((ts >= ? AND ts < ?) OR (ts < ? AND rcv < ?))"
	args := []any{r.Epoch2000, r.Cutoff, r.Epoch2000, r.Cutoff}
	if r.Channel != 0 {
		where = "ch = ? AND " + where
		args = append([]any{r.Channel}, args...)
	}
	stmt := "DELETE FROM points WHERE (ch, ts, seq) IN (SELECT ch, ts, seq FROM points WHERE " + where + " LIMIT " + strconv.Itoa(size) + ")"
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		var n int64
		err := p.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, stmt, args...)
			if err != nil {
				return err
			}
			n, err = res.RowsAffected()
			return err
		})
		total += n
		if err != nil || n < int64(size) {
			return total, err
		}
	}
}

// Count implements store.Points.
func (p points) Count(ctx context.Context, ch int64) (int64, error) {
	var n int64
	err := p.d.db.QueryRowContext(ctx, "SELECT count(*) FROM points WHERE ch = ?", ch).Scan(&n)
	return n, err
}
