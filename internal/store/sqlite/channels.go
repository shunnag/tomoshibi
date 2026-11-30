// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

type channels struct{ d *DB }

const channelCols = "id, user_id, write_key, read_key, name, descr, fields, thresh, public, showlocation, lat, lng, photoid, phototitle, bd, prop, created_zone, min_interval_ms, daily_cap, retention_days, created, modified"

type fieldJSON struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

func (c channels) Create(ctx context.Context, in store.ChannelCreate) (domain.Channel, *domain.Board, error) {
	tx, err := c.d.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Channel{}, nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if in.MaxPerUser > 0 {
		var n int64
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM channels WHERE user_id = ?", in.UserID).Scan(&n); err != nil {
			return domain.Channel{}, nil, err
		}
		if n >= in.MaxPerUser {
			return domain.Channel{}, nil, &store.QuotaError{Limit: "maxCh", Max: in.MaxPerUser}
		}
	}
	id, err := c.d.pickID(ctx, tx, "channel", in.ID)
	if err != nil {
		return domain.Channel{}, nil, err
	}
	fields := domain.DefaultFields()
	if in.Fields != nil {
		fields = *in.Fields
	}
	fj := make([]fieldJSON, 8)
	for i, f := range fields {
		fj[i] = fieldJSON(f)
	}
	fieldsJSON, _ := json.Marshal(fj)
	zone := in.CreatedZone
	if zone == "" {
		zone = domain.ZoneAuto
	}
	now := ms(in.Now)
	_, err = tx.ExecContext(ctx, `INSERT INTO channels(id, user_id, write_key, read_key, name, descr, fields, public, created_zone, created, modified)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, in.UserID, in.WriteKey, in.ReadKey, in.Name, in.Desc, string(fieldsJSON), b2i(in.Public), string(zone), now, now)
	if err != nil {
		if isConstraint(err) {
			return domain.Channel{}, nil, fmt.Errorf("%w: channel id %d in use or owner missing", store.ErrConflict, id)
		}
		return domain.Channel{}, nil, err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO channel_state(ch) VALUES (?)", id); err != nil {
		return domain.Channel{}, nil, err
	}
	for pos, k := range in.DevKeys {
		if _, err := tx.ExecContext(ctx, "INSERT INTO device_keys(user_id, dev_key, ch, pos) VALUES (?, ?, ?, ?)", in.UserID, k, id, pos); err != nil {
			if isConstraint(err) {
				return domain.Channel{}, nil, fmt.Errorf("%w: device key %q already used by this user", store.ErrConflict, k)
			}
			return domain.Channel{}, nil, err
		}
	}
	var boardID int64
	if b := in.DefaultBoard; b != nil {
		boardID, err = c.d.pickID(ctx, tx, "board", b.ID)
		if err != nil {
			return domain.Channel{}, nil, err
		}
		if err := insertBoard(ctx, tx, boardID, in.UserID, id, *b); err != nil {
			return domain.Channel{}, nil, err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE channels SET bd = ? WHERE id = ?", boardID, id); err != nil {
			return domain.Channel{}, nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return domain.Channel{}, nil, err
	}
	ch, err := c.Get(ctx, id)
	if err != nil || boardID == 0 {
		return ch, nil, err
	}
	b, err := boards(c).Get(ctx, boardID)
	if err != nil {
		return ch, nil, err
	}
	return ch, &b, nil
}

func (c channels) Get(ctx context.Context, id int64) (domain.Channel, error) {
	ch, err := scanChannel(c.d.db.QueryRowContext(ctx, "SELECT "+channelCols+" FROM channels WHERE id = ?", id))
	if err != nil {
		return ch, err
	}
	rows, err := c.d.db.QueryContext(ctx, "SELECT dev_key FROM device_keys WHERE ch = ? ORDER BY pos", id)
	if err != nil {
		return ch, err
	}
	defer func() { _ = rows.Close() }()
	ch.DevKeys = []string{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return ch, err
		}
		ch.DevKeys = append(ch.DevKeys, k)
	}
	return ch, rows.Err()
}

func (c channels) State(ctx context.Context, id int64) (domain.ChannelState, error) {
	var st domain.ChannelState
	var last sql.NullString
	var rejected string
	err := c.d.db.QueryRowContext(ctx, "SELECT ch, lastpost, last_point, day, day_count, bad_created, rejected FROM channel_state WHERE ch = ?", id).
		Scan(&st.Channel, &st.LastPost, &last, &st.Day, &st.DayCount, &st.BadCreated, &rejected)
	if err != nil {
		return st, notFound(err)
	}
	if err := json.Unmarshal([]byte(rejected), &st.Rejected); err != nil {
		return st, fmt.Errorf("sqlite: channel_state.rejected: %w", err)
	}
	if last.Valid {
		var p domain.Point
		if err := json.Unmarshal([]byte(last.String), &p); err != nil {
			return st, fmt.Errorf("sqlite: channel_state.last_point: %w", err)
		}
		st.LastPoint = &p
	}
	return st, nil
}

func (c channels) ListByUser(ctx context.Context, userID int64) ([]domain.Channel, error) {
	rows, err := c.d.db.QueryContext(ctx, "SELECT id FROM channels WHERE user_id = ? ORDER BY id", userID)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	out := make([]domain.Channel, 0, len(ids))
	for _, id := range ids {
		ch, err := c.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, ch)
	}
	return out, nil
}

func scanChannel(r scanner) (domain.Channel, error) {
	var ch domain.Channel
	var fields, thresh, prop, zone string
	var pub, showloc int
	var bd, minInt, cap, ret sql.NullInt64
	var created, modified int64
	err := r.Scan(&ch.ID, &ch.UserID, &ch.WriteKey, &ch.ReadKey, &ch.Name, &ch.Desc, &fields, &thresh, &pub, &showloc,
		&ch.Lat, &ch.Lng, &ch.PhotoID, &ch.PhotoTitle, &bd, &prop, &zone, &minInt, &cap, &ret, &created, &modified)
	if err != nil {
		return ch, notFound(err)
	}
	var fj []fieldJSON
	if err := json.Unmarshal([]byte(fields), &fj); err != nil || len(fj) != 8 {
		return ch, fmt.Errorf("sqlite: channels.fields of %d: %v", ch.ID, err)
	}
	for i := range fj {
		ch.Fields[i] = domain.Field(fj[i])
	}
	if err := json.Unmarshal([]byte(thresh), &ch.Thresh); err != nil {
		return ch, fmt.Errorf("sqlite: channels.thresh: %w", err)
	}
	if err := json.Unmarshal([]byte(prop), &ch.Prop); err != nil {
		return ch, fmt.Errorf("sqlite: channels.prop: %w", err)
	}
	ch.Public, ch.ShowLocation = pub != 0, showloc != 0
	ch.DefaultBoard = bd.Int64
	ch.CreatedZone = domain.CreatedZone(zone)
	ch.MinIntervalMs, ch.DailyCap, ch.RetentionDays = nullInt(minInt), nullInt(cap), nullInt(ret)
	ch.Created, ch.Modified = fromMs(created), fromMs(modified)
	return ch, nil
}
