// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

type channels struct{ d *DB }

const channelCols = "id, user_id, write_key, read_key, name, descr, fields, thresh, public, showlocation, lat, lng, photoid, phototitle, bd, prop, created_zone, min_interval_ms, daily_cap, retention_days, created, modified"

type fieldJSON struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

func fieldsJSON(fields [8]domain.Field) string {
	fj := make([]fieldJSON, 8)
	for i, f := range fields {
		fj[i] = fieldJSON(f)
	}
	b, _ := json.Marshal(fj)
	return string(b)
}

func jsonText(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}

func (c channels) Create(ctx context.Context, in store.ChannelCreate) (domain.Channel, *domain.Board, error) {
	var id, boardID int64
	err := c.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		if in.MaxPerUser > 0 {
			var n int64
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM channels WHERE user_id = ?", in.UserID).Scan(&n); err != nil {
				return err
			}
			if n >= in.MaxPerUser {
				return &store.QuotaError{Limit: "maxCh", Max: in.MaxPerUser}
			}
		}
		var err error
		if id, err = c.d.pickID(ctx, tx, "channel", in.ID); err != nil {
			return err
		}
		fields := domain.DefaultFields()
		if in.Fields != nil {
			fields = *in.Fields
		}
		zone := in.CreatedZone
		if zone == "" {
			zone = domain.ZoneAuto
		}
		now := ms(in.Now)
		_, err = tx.ExecContext(ctx, `INSERT INTO channels(id, user_id, write_key, read_key, name, descr, fields, public, created_zone, created, modified)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, in.UserID, in.WriteKey, in.ReadKey, in.Name, in.Desc, fieldsJSON(fields), b2i(in.Public), string(zone), now, now)
		if err != nil {
			if isConstraint(err) {
				return fmt.Errorf("%w: channel id %d in use or owner missing", store.ErrConflict, id)
			}
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO channel_state(ch) VALUES (?)", id); err != nil {
			return err
		}
		if err := insertDevKeys(ctx, tx, in.UserID, id, in.DevKeys); err != nil {
			return err
		}
		boardID = 0
		if b := in.DefaultBoard; b != nil {
			if boardID, err = c.d.pickID(ctx, tx, "board", b.ID); err != nil {
				return err
			}
			if err := insertBoard(ctx, tx, boardID, in.UserID, id, *b); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE channels SET bd = ? WHERE id = ?", boardID, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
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

func insertDevKeys(ctx context.Context, tx *sql.Tx, userID, ch int64, keys []string) error {
	for pos, k := range keys {
		if _, err := tx.ExecContext(ctx, "INSERT INTO device_keys(user_id, dev_key, ch, pos) VALUES (?, ?, ?, ?)", userID, k, ch, pos); err != nil {
			if isConstraint(err) {
				return fmt.Errorf("%w: device key %q already used by this user", store.ErrConflict, k)
			}
			return err
		}
	}
	return nil
}

func (c channels) Get(ctx context.Context, id int64) (domain.Channel, error) {
	list, err := c.list(ctx, "id = ?", "", id)
	if err != nil {
		return domain.Channel{}, err
	}
	if len(list) == 0 {
		return domain.Channel{}, store.ErrNotFound
	}
	return list[0], nil
}

// list loads the channels matching where (ordered by id, then the suffix,
// e.g. LIMIT) together with their device keys.
func (c channels) list(ctx context.Context, where, suffix string, args ...any) ([]domain.Channel, error) {
	rows, err := c.d.db.QueryContext(ctx, "SELECT "+channelCols+" FROM channels WHERE "+where+" ORDER BY id"+suffix, args...)
	if err != nil {
		return nil, err
	}
	out := []domain.Channel{}
	index := map[int64]int{}
	for rows.Next() {
		ch, err := scanChannel(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		ch.DevKeys = []string{}
		index[ch.ID] = len(out)
		out = append(out, ch)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}
	ids := make([]any, len(out))
	marks := make([]string, len(out))
	for i, ch := range out {
		ids[i], marks[i] = ch.ID, "?"
	}
	krows, err := c.d.db.QueryContext(ctx, "SELECT ch, dev_key FROM device_keys WHERE ch IN ("+strings.Join(marks, ",")+") ORDER BY ch, pos", ids...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = krows.Close() }()
	for krows.Next() {
		var ch int64
		var k string
		if err := krows.Scan(&ch, &k); err != nil {
			return nil, err
		}
		if i, ok := index[ch]; ok {
			out[i].DevKeys = append(out[i].DevKeys, k)
		}
	}
	return out, krows.Err()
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
	return c.list(ctx, "user_id = ?", "", userID)
}

func (c channels) List(ctx context.Context, p store.Page) ([]domain.Channel, int64, error) {
	var total int64
	if err := c.d.db.QueryRowContext(ctx, "SELECT count(*) FROM channels").Scan(&total); err != nil {
		return nil, 0, err
	}
	list, err := c.list(ctx, "1", limitOffset(p))
	return list, total, err
}

func (c channels) CountByUser(ctx context.Context, userID int64) (int64, error) {
	var n int64
	err := c.d.db.QueryRowContext(ctx, "SELECT count(*) FROM channels WHERE user_id = ?", userID).Scan(&n)
	return n, err
}

// overrideArg maps a per-channel limit patch: -1 resets to the instance
// value (NULL).
func overrideArg(v int64) any {
	if v < 0 {
		return nil
	}
	return v
}

func (c channels) Update(ctx context.Context, id int64, p store.ChannelPatch) (domain.Channel, error) {
	var set []string
	var args []any
	add := func(col string, v any) {
		set = append(set, col+" = ?")
		args = append(args, v)
	}
	if p.WriteKey != nil {
		add("write_key", *p.WriteKey)
	}
	if p.ReadKey != nil {
		add("read_key", *p.ReadKey)
	}
	if p.Name != nil {
		add("name", *p.Name)
	}
	if p.Desc != nil {
		add("descr", *p.Desc)
	}
	if p.Fields != nil {
		add("fields", fieldsJSON(*p.Fields))
	}
	if p.Thresh != nil {
		t := *p.Thresh
		if t == nil {
			t = map[string]float64{}
		}
		s, err := jsonText(t)
		if err != nil {
			return domain.Channel{}, err
		}
		add("thresh", s)
	}
	if p.Public != nil {
		add("public", b2i(*p.Public))
	}
	if p.ShowLocation != nil {
		add("showlocation", b2i(*p.ShowLocation))
	}
	if p.Lat != nil {
		add("lat", *p.Lat)
	}
	if p.Lng != nil {
		add("lng", *p.Lng)
	}
	if p.PhotoID != nil {
		add("photoid", *p.PhotoID)
	}
	if p.PhotoTitle != nil {
		add("phototitle", *p.PhotoTitle)
	}
	if p.DefaultBoard != nil {
		add("bd", nullID(*p.DefaultBoard))
	}
	if p.Prop != nil {
		pr := *p.Prop
		if pr == nil {
			pr = []string{}
		}
		s, err := jsonText(pr)
		if err != nil {
			return domain.Channel{}, err
		}
		add("prop", s)
	}
	if p.CreatedZone != nil {
		z := *p.CreatedZone
		if z == "" {
			z = domain.ZoneAuto
		}
		add("created_zone", string(z))
	}
	if p.MinIntervalMs != nil {
		add("min_interval_ms", overrideArg(*p.MinIntervalMs))
	}
	if p.DailyCap != nil {
		add("daily_cap", overrideArg(*p.DailyCap))
	}
	if p.RetentionDays != nil {
		add("retention_days", overrideArg(*p.RetentionDays))
	}
	if !p.Now.IsZero() {
		add("modified", ms(p.Now))
	}
	err := c.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		if len(set) == 0 {
			var one int
			return notFound(tx.QueryRowContext(ctx, "SELECT 1 FROM channels WHERE id = ?", id).Scan(&one))
		}
		res, err := tx.ExecContext(ctx, "UPDATE channels SET "+strings.Join(set, ", ")+" WHERE id = ?", append(args, id)...)
		if err != nil && isConstraint(err) {
			return fmt.Errorf("%w: %v", store.ErrConflict, err)
		}
		return mustAffect(res, err)
	})
	if err != nil {
		return domain.Channel{}, err
	}
	return c.Get(ctx, id)
}

func (c channels) SetDeviceKeys(ctx context.Context, id int64, keys []string) error {
	return c.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		var user int64
		if err := tx.QueryRowContext(ctx, "SELECT user_id FROM channels WHERE id = ?", id).Scan(&user); err != nil {
			return notFound(err)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM device_keys WHERE ch = ?", id); err != nil {
			return err
		}
		return insertDevKeys(ctx, tx, user, id, keys)
	})
}

func (c channels) DeviceKeys(ctx context.Context, userID int64) ([]store.DeviceKey, error) {
	rows, err := c.d.db.QueryContext(ctx, "SELECT dev_key, ch, pos FROM device_keys WHERE user_id = ? ORDER BY ch, pos", userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []store.DeviceKey{}
	for rows.Next() {
		var k store.DeviceKey
		if err := rows.Scan(&k.Key, &k.Channel, &k.Pos); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// Delete removes the channel with its points, state, device keys and
// monitors (the last three by foreign-key cascade). Boards and charts stay.
func (c channels) Delete(ctx context.Context, id int64) error {
	return c.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM points WHERE ch = ?", id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM import_batches WHERE ch = ?", id); err != nil {
			return err
		}
		return mustAffect(tx.ExecContext(ctx, "DELETE FROM channels WHERE id = ?", id))
	})
}

func (c channels) CountRejected(ctx context.Context, id int64, reason string) error {
	path := "$." + jsonPathKey(reason)
	return c.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		return mustAffect(tx.ExecContext(ctx, "UPDATE channel_state SET rejected = json_set(rejected, ?, COALESCE(json_extract(rejected, ?), 0) + 1) WHERE ch = ?",
			path, path, id))
	})
}

func (c channels) AddRejected(ctx context.Context, counts map[int64]map[string]int64) error {
	if len(counts) == 0 {
		return nil
	}
	return c.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		stmt, err := tx.PrepareContext(ctx, "UPDATE channel_state SET rejected = json_set(rejected, ?, COALESCE(json_extract(rejected, ?), 0) + ?) WHERE ch = ?")
		if err != nil {
			return err
		}
		defer func() { _ = stmt.Close() }()
		for id, reasons := range counts {
			for reason, n := range reasons {
				if n == 0 {
					continue
				}
				path := "$." + jsonPathKey(reason)
				if _, err := stmt.ExecContext(ctx, path, path, n, id); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// jsonPathKey quotes a member name for an SQLite JSON path.
func jsonPathKey(s string) string {
	return "\"" + strings.NewReplacer("\\", "\\\\", "\"", "\\\"").Replace(s) + "\""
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
