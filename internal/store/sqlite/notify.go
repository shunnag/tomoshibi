// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

type notify struct{ d *DB }

const targetCols = "id, user_id, name, service, preset, param_enc, created"

const outboxCols = "id, target_id, ch, kind, payload, attempts, next_try, state, last_error, created, sent_at"

func (n notify) CreateTarget(ctx context.Context, t store.TargetCreate) (domain.NotifyTarget, error) {
	preset := t.Preset
	if preset == "" {
		preset = "generic"
	}
	param := t.ParamEnc
	if param == nil {
		param = []byte{}
	}
	var id int64
	err := n.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		if t.MaxPerUser > 0 {
			var c int64
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM notify_targets WHERE user_id = ?", t.UserID).Scan(&c); err != nil {
				return err
			}
			if c >= t.MaxPerUser {
				return &store.QuotaError{Limit: "maxNtf", Max: t.MaxPerUser}
			}
		}
		var err error
		if id, err = n.d.pickID(ctx, tx, "notify", t.ID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO notify_targets("+targetCols+") VALUES (?, ?, ?, ?, ?, ?, ?)",
			id, t.UserID, t.Name, string(t.Service), preset, param, ms(t.Now))
		if err != nil && isConstraint(err) {
			return fmt.Errorf("%w: target id %d in use or owner missing", store.ErrConflict, id)
		}
		return err
	})
	if err != nil {
		return domain.NotifyTarget{}, err
	}
	return n.Target(ctx, id)
}

func (n notify) Target(ctx context.Context, id int64) (domain.NotifyTarget, error) {
	return scanTarget(n.d.db.QueryRowContext(ctx, "SELECT "+targetCols+" FROM notify_targets WHERE id = ?", id))
}

func (n notify) Targets(ctx context.Context, userID int64) ([]domain.NotifyTarget, error) {
	rows, err := n.d.db.QueryContext(ctx, "SELECT "+targetCols+" FROM notify_targets WHERE user_id = ? ORDER BY id", userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []domain.NotifyTarget{}
	for rows.Next() {
		t, err := scanTarget(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (n notify) UpdateTarget(ctx context.Context, id int64, p store.TargetPatch) (domain.NotifyTarget, error) {
	err := n.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		q, args := "UPDATE notify_targets SET id = id", []any{}
		if p.Name != nil {
			q += ", name = ?"
			args = append(args, *p.Name)
		}
		if p.Preset != nil {
			q += ", preset = ?"
			args = append(args, *p.Preset)
		}
		if p.ParamEnc != nil {
			q += ", param_enc = ?"
			args = append(args, p.ParamEnc)
		}
		return mustAffect(tx.ExecContext(ctx, q+" WHERE id = ?", append(args, id)...))
	})
	if err != nil {
		return domain.NotifyTarget{}, err
	}
	return n.Target(ctx, id)
}

// DeleteTarget removes the target with its delivery log; monitors that used
// it are left without a target.
func (n notify) DeleteTarget(ctx context.Context, id int64) error {
	return n.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		if err := mustAffect(tx.ExecContext(ctx, "DELETE FROM notify_targets WHERE id = ?", id)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM outbox WHERE target_id = ?", id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE monitors SET notify_id = NULL WHERE notify_id = ?", id)
		return err
	})
}

func (n notify) Enqueue(ctx context.Context, item domain.OutboxItem) (int64, error) {
	state := item.State
	if state == "" {
		state = domain.OutboxPending
	}
	next := item.NextTry
	if next.IsZero() {
		next = item.Created
	}
	var id int64
	err := n.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "INSERT INTO outbox(target_id, ch, kind, payload, attempts, next_try, state, last_error, created, sent_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			item.TargetID, nullID(item.Channel), item.Kind, item.Payload, item.Attempts, ms(next), string(state), nullString(item.LastError), ms(item.Created), nullTime(item.SentAt))
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

func (n notify) Due(ctx context.Context, now time.Time, limit int) ([]domain.OutboxItem, error) {
	q := "SELECT " + outboxCols + " FROM outbox WHERE state = 'pending' AND next_try <= ? ORDER BY next_try, id"
	args := []any{ms(now)}
	if limit > 0 {
		q += " LIMIT ?"
		args = append(args, limit)
	}
	return n.items(ctx, q, args...)
}

func (n notify) MarkSent(ctx context.Context, id int64, at time.Time) error {
	return n.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		return mustAffect(tx.ExecContext(ctx, "UPDATE outbox SET state = 'sent', sent_at = ?, attempts = attempts + 1 WHERE id = ?", ms(at), id))
	})
}

func (n notify) MarkFailed(ctx context.Context, id int64, attempts int, next time.Time, lastErr string, final bool) error {
	state := domain.OutboxPending
	if final {
		state = domain.OutboxFailed
	}
	return n.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		return mustAffect(tx.ExecContext(ctx, "UPDATE outbox SET state = ?, attempts = ?, next_try = ?, last_error = ? WHERE id = ?",
			string(state), attempts, ms(next), lastErr, id))
	})
}

func (n notify) Log(ctx context.Context, targetID int64, limit int) ([]domain.OutboxItem, error) {
	q := "SELECT " + outboxCols + " FROM outbox WHERE target_id = ? ORDER BY id DESC"
	args := []any{targetID}
	if limit > 0 {
		q += " LIMIT ?"
		args = append(args, limit)
	}
	return n.items(ctx, q, args...)
}

func (n notify) items(ctx context.Context, q string, args ...any) ([]domain.OutboxItem, error) {
	rows, err := n.d.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []domain.OutboxItem{}
	for rows.Next() {
		var it domain.OutboxItem
		var ch, sent sql.NullInt64
		var lastErr sql.NullString
		var state string
		var next, created int64
		if err := rows.Scan(&it.ID, &it.TargetID, &ch, &it.Kind, &it.Payload, &it.Attempts, &next, &state, &lastErr, &created, &sent); err != nil {
			return nil, err
		}
		it.Channel, it.State, it.LastError = ch.Int64, domain.OutboxState(state), lastErr.String
		it.NextTry, it.Created, it.SentAt = fromMs(next), fromMs(created), timePtr(sent)
		out = append(out, it)
	}
	return out, rows.Err()
}

func scanTarget(r scanner) (domain.NotifyTarget, error) {
	var t domain.NotifyTarget
	var service string
	var created int64
	if err := r.Scan(&t.ID, &t.UserID, &t.Name, &service, &t.Preset, &t.ParamEnc, &created); err != nil {
		return t, notFound(err)
	}
	t.Service, t.Created = domain.NotifyService(service), fromMs(created)
	return t, nil
}
