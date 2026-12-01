// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

type monitors struct{ d *DB }

const monitorCols = "id, ch, kind, pos, cfg, notify_id, active, notified, armed_at, updated"

type aliveCfg struct {
	Alive int `json:"alive"`
}

type dataCfg struct {
	Field string  `json:"field"`
	Num   int     `json:"num"`
	Calc  string  `json:"calc"`
	Eval  string  `json:"eval"`
	Val1  float64 `json:"val1"`
	Val2  float64 `json:"val2"`
}

func (m monitors) Alive(ctx context.Context, ch int64) (domain.Monitor, error) {
	return scanMonitor(m.d.db.QueryRowContext(ctx, "SELECT "+monitorCols+" FROM monitors WHERE ch = ? AND kind = 'alive'", ch))
}

func (m monitors) PutAlive(ctx context.Context, ch int64, x store.MonitorSpec) (domain.Monitor, error) {
	cfg, err := jsonText(aliveCfg{Alive: x.AliveMinutes})
	if err != nil {
		return domain.Monitor{}, err
	}
	var id int64
	err = m.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		if err := channelExists(ctx, tx, ch); err != nil {
			return err
		}
		err := tx.QueryRowContext(ctx, "SELECT id FROM monitors WHERE ch = ? AND kind = 'alive'", ch).Scan(&id)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			res, err := tx.ExecContext(ctx, "INSERT INTO monitors(ch, kind, pos, cfg, notify_id, active, notified, armed_at, updated) VALUES (?, 'alive', 0, ?, ?, ?, ?, ?, ?)",
				ch, cfg, nullID(x.NotifyID), b2i(x.Active), b2i(x.Notified), nullTime(x.ArmedAt), ms(x.Now))
			if err != nil {
				return err
			}
			id, err = res.LastInsertId()
			return err
		case err != nil:
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE monitors SET cfg = ?, notify_id = ?, active = ?, notified = ?, armed_at = ?, updated = ? WHERE id = ?",
			cfg, nullID(x.NotifyID), b2i(x.Active), b2i(x.Notified), nullTime(x.ArmedAt), ms(x.Now), id)
		return err
	})
	if err != nil {
		return domain.Monitor{}, err
	}
	return m.byID(ctx, id)
}

func (m monitors) DeleteAlive(ctx context.Context, ch int64) error {
	return m.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		return mustAffect(tx.ExecContext(ctx, "DELETE FROM monitors WHERE ch = ? AND kind = 'alive'", ch))
	})
}

func (m monitors) DataRules(ctx context.Context, ch int64) ([]domain.Monitor, error) {
	return m.list(ctx, "SELECT "+monitorCols+" FROM monitors WHERE ch = ? AND kind = 'data' ORDER BY pos", ch)
}

func dataRuleCfg(r domain.DataRule) (string, error) {
	return jsonText(dataCfg(r))
}

func (m monitors) AddDataRule(ctx context.Context, ch int64, x store.MonitorSpec) (domain.Monitor, error) {
	cfg, err := dataRuleCfg(x.Rule)
	if err != nil {
		return domain.Monitor{}, err
	}
	var id int64
	err = m.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		if err := channelExists(ctx, tx, ch); err != nil {
			return err
		}
		var pos int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM monitors WHERE ch = ? AND kind = 'data'", ch).Scan(&pos); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "INSERT INTO monitors(ch, kind, pos, cfg, notify_id, active, notified, armed_at, updated) VALUES (?, 'data', ?, ?, ?, ?, ?, ?, ?)",
			ch, pos, cfg, nullID(x.NotifyID), b2i(x.Active), b2i(x.Notified), nullTime(x.ArmedAt), ms(x.Now))
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return domain.Monitor{}, err
	}
	return m.byID(ctx, id)
}

func (m monitors) UpdateDataRule(ctx context.Context, ch int64, index int, x store.MonitorSpec) (domain.Monitor, error) {
	cfg, err := dataRuleCfg(x.Rule)
	if err != nil {
		return domain.Monitor{}, err
	}
	var id int64
	err = m.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, "SELECT id FROM monitors WHERE ch = ? AND kind = 'data' AND pos = ?", ch, index).Scan(&id); err != nil {
			return notFound(err)
		}
		_, err := tx.ExecContext(ctx, "UPDATE monitors SET cfg = ?, notify_id = ?, active = ?, notified = ?, armed_at = ?, updated = ? WHERE id = ?",
			cfg, nullID(x.NotifyID), b2i(x.Active), b2i(x.Notified), nullTime(x.ArmedAt), ms(x.Now), id)
		return err
	})
	if err != nil {
		return domain.Monitor{}, err
	}
	return m.byID(ctx, id)
}

func (m monitors) DeleteDataRule(ctx context.Context, ch int64, index int) error {
	return m.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		if err := mustAffect(tx.ExecContext(ctx, "DELETE FROM monitors WHERE ch = ? AND kind = 'data' AND pos = ?", ch, index)); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE monitors SET pos = pos - 1 WHERE ch = ? AND kind = 'data' AND pos > ?", ch, index)
		return err
	})
}

func (m monitors) ListByUser(ctx context.Context, userID int64) ([]domain.Monitor, error) {
	return m.list(ctx, "SELECT m.id, m.ch, m.kind, m.pos, m.cfg, m.notify_id, m.active, m.notified, m.armed_at, m.updated FROM monitors m JOIN channels c ON c.id = m.ch WHERE c.user_id = ? ORDER BY m.ch, m.kind, m.pos", userID)
}

func (m monitors) ListActive(ctx context.Context, kind domain.MonitorKind) ([]domain.Monitor, error) {
	return m.list(ctx, "SELECT "+monitorCols+" FROM monitors WHERE kind = ? AND active = 1 ORDER BY ch, pos", string(kind))
}

func (m monitors) SetLatch(ctx context.Context, id int64, notified bool, armedAt *time.Time, now time.Time) error {
	return m.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		return mustAffect(tx.ExecContext(ctx, "UPDATE monitors SET notified = ?, armed_at = ?, updated = ? WHERE id = ?",
			b2i(notified), nullTime(armedAt), ms(now), id))
	})
}

func (m monitors) byID(ctx context.Context, id int64) (domain.Monitor, error) {
	return scanMonitor(m.d.db.QueryRowContext(ctx, "SELECT "+monitorCols+" FROM monitors WHERE id = ?", id))
}

func (m monitors) list(ctx context.Context, q string, args ...any) ([]domain.Monitor, error) {
	rows, err := m.d.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []domain.Monitor{}
	for rows.Next() {
		x, err := scanMonitor(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func channelExists(ctx context.Context, tx *sql.Tx, ch int64) error {
	var one int
	return notFound(tx.QueryRowContext(ctx, "SELECT 1 FROM channels WHERE id = ?", ch).Scan(&one))
}

func scanMonitor(r scanner) (domain.Monitor, error) {
	var x domain.Monitor
	var kind, cfg string
	var notifyID, armed sql.NullInt64
	var active, notified int
	var updated int64
	if err := r.Scan(&x.ID, &x.Channel, &kind, &x.Pos, &cfg, &notifyID, &active, &notified, &armed, &updated); err != nil {
		return x, notFound(err)
	}
	x.Kind = domain.MonitorKind(kind)
	x.NotifyID, x.Active, x.Notified = notifyID.Int64, active != 0, notified != 0
	x.ArmedAt, x.Updated = timePtr(armed), fromMs(updated)
	switch x.Kind {
	case domain.MonitorAlive:
		var c aliveCfg
		if err := json.Unmarshal([]byte(cfg), &c); err != nil {
			return x, fmt.Errorf("sqlite: monitors.cfg of %d: %w", x.ID, err)
		}
		x.AliveMinutes = c.Alive
	default:
		var c dataCfg
		if err := json.Unmarshal([]byte(cfg), &c); err != nil {
			return x, fmt.Errorf("sqlite: monitors.cfg of %d: %w", x.ID, err)
		}
		x.Rule = domain.DataRule(c)
	}
	return x, nil
}
