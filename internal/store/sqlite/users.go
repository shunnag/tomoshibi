// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

type users struct{ d *DB }

const userCols = "id, email, name, password_hash, role, state, user_key, paid, prop, max_ch, max_bd, max_ntf, locale, created, last_login"

func (u users) Create(ctx context.Context, c store.UserCreate) (domain.User, error) {
	role, state, locale := c.Role, c.State, c.Locale
	if role == "" {
		role = domain.RoleMember
	}
	if state == "" {
		state = domain.UserActive
	}
	if locale == "" {
		locale = "ja"
	}
	prop := c.Prop
	if prop == nil {
		prop = []string{}
	}
	propJSON, err := jsonText(prop)
	if err != nil {
		return domain.User{}, err
	}
	var pw, key any
	if c.PasswordHash != "" {
		pw = c.PasswordHash
	}
	if c.UserKey != "" {
		key = c.UserKey
	}
	var id int64
	err = u.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		if id, err = u.d.pickID(ctx, tx, "user", c.ID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO users(id, email, name, password_hash, role, state, user_key, user_key_mac, paid, prop, locale, created)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, c.Email, c.Name, pw, string(role), string(state), key, u.d.nullMAC(macUserKey, c.UserKey), b2i(c.Paid), propJSON, locale, ms(c.Now))
		if err != nil && isConstraint(err) {
			return fmt.Errorf("%w: user id, e-mail or user key in use", store.ErrConflict)
		}
		return err
	})
	if err != nil {
		return domain.User{}, err
	}
	return u.Get(ctx, id)
}

func (u users) Get(ctx context.Context, id int64) (domain.User, error) {
	return scanUser(u.d.db.QueryRowContext(ctx, "SELECT "+userCols+" FROM users WHERE id = ?", id))
}

func (u users) ByEmail(ctx context.Context, email string) (domain.User, error) {
	return scanUser(u.d.db.QueryRowContext(ctx, "SELECT "+userCols+" FROM users WHERE email = ?", email))
}

// ByUserKey implements store.Users: the row is found by the lookup hash of
// the key and confirmed with a constant-time comparison.
func (u users) ByUserKey(ctx context.Context, key string) (domain.User, error) {
	if key == "" {
		return domain.User{}, store.ErrNotFound
	}
	x, err := scanUser(u.d.db.QueryRowContext(ctx, "SELECT "+userCols+" FROM users WHERE user_key_mac = ?", u.d.lookupMAC(macUserKey, key)))
	if err != nil {
		return domain.User{}, err
	}
	if !keyMatches(key, x.UserKey) {
		return domain.User{}, store.ErrNotFound
	}
	return x, nil
}

func (u users) Count(ctx context.Context) (int64, error) {
	var n int64
	err := u.d.db.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&n)
	return n, err
}

// List implements store.Users: Search is a plain case-insensitive substring
// of the e-mail or the name (no pattern characters).
func (u users) List(ctx context.Context, q store.UserQuery) ([]domain.User, int64, error) {
	where, args := "1", []any{}
	if q.Search != "" {
		where = "(instr(lower(email), lower(?)) > 0 OR instr(lower(name), lower(?)) > 0)"
		args = append(args, q.Search, q.Search)
	}
	var total int64
	if err := u.d.db.QueryRowContext(ctx, "SELECT count(*) FROM users WHERE "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := u.d.db.QueryContext(ctx, "SELECT "+userCols+" FROM users WHERE "+where+" ORDER BY id"+limitOffset(q.Page), args...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	out := []domain.User{}
	for rows.Next() {
		x, err := scanUser(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, x)
	}
	return out, total, rows.Err()
}

func (u users) Update(ctx context.Context, id int64, p store.UserPatch) (domain.User, error) {
	var set []string
	var args []any
	add := func(col string, v any) {
		set = append(set, col+" = ?")
		args = append(args, v)
	}
	if p.Email != nil {
		add("email", *p.Email)
	}
	if p.Name != nil {
		add("name", *p.Name)
	}
	if p.PasswordHash != nil {
		if *p.PasswordHash == "" {
			add("password_hash", nil)
		} else {
			add("password_hash", *p.PasswordHash)
		}
	}
	if p.Role != nil {
		add("role", string(*p.Role))
	}
	if p.State != nil {
		add("state", string(*p.State))
	}
	if p.UserKey != nil {
		if *p.UserKey == "" {
			add("user_key", nil)
		} else {
			add("user_key", *p.UserKey)
		}
		add("user_key_mac", u.d.nullMAC(macUserKey, *p.UserKey))
	}
	if p.Locale != nil {
		add("locale", *p.Locale)
	}
	if p.Paid != nil {
		add("paid", b2i(*p.Paid))
	}
	if p.Prop != nil {
		pr := *p.Prop
		if pr == nil {
			pr = []string{}
		}
		s, err := jsonText(pr)
		if err != nil {
			return domain.User{}, err
		}
		add("prop", s)
	}
	if p.MaxCh != nil {
		add("max_ch", overrideArg(*p.MaxCh))
	}
	if p.MaxBd != nil {
		add("max_bd", overrideArg(*p.MaxBd))
	}
	if p.MaxNtf != nil {
		add("max_ntf", overrideArg(*p.MaxNtf))
	}
	if p.LastLogin != nil {
		add("last_login", ms(*p.LastLogin))
	}
	err := u.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		if len(set) == 0 {
			var one int
			return notFound(tx.QueryRowContext(ctx, "SELECT 1 FROM users WHERE id = ?", id).Scan(&one))
		}
		res, err := tx.ExecContext(ctx, "UPDATE users SET "+strings.Join(set, ", ")+" WHERE id = ?", append(args, id)...)
		if err != nil && isConstraint(err) {
			return fmt.Errorf("%w: e-mail or user key in use", store.ErrConflict)
		}
		return mustAffect(res, err)
	})
	if err != nil {
		return domain.User{}, err
	}
	return u.Get(ctx, id)
}

// Delete removes the user and everything the user owns in one transaction.
// Charts of other users that reference the deleted channels remain.
func (u users) Delete(ctx context.Context, id int64) error {
	return u.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		var one int
		if err := tx.QueryRowContext(ctx, "SELECT 1 FROM users WHERE id = ?", id).Scan(&one); err != nil {
			return notFound(err)
		}
		for _, stmt := range []string{
			"DELETE FROM points WHERE ch IN (SELECT id FROM channels WHERE user_id = ?)",
			"DELETE FROM channels WHERE user_id = ?", // state, device keys, monitors cascade
			"DELETE FROM device_keys WHERE user_id = ?",
			"DELETE FROM boards WHERE user_id = ?", // charts, kiosk links, kiosk sessions cascade
			"DELETE FROM charts WHERE user_id = ?",
			"DELETE FROM outbox WHERE target_id IN (SELECT id FROM notify_targets WHERE user_id = ?)",
			"DELETE FROM notify_targets WHERE user_id = ?",
			"DELETE FROM import_batches WHERE user_id = ?",
			"DELETE FROM sessions WHERE user_id = ?",
			"DELETE FROM user_tokens WHERE user_id = ?",
			"DELETE FROM users WHERE id = ?",
		} {
			if _, err := tx.ExecContext(ctx, stmt, id); err != nil {
				return err
			}
		}
		return nil
	})
}

func (u users) CreateToken(ctx context.Context, t domain.UserToken) error {
	return u.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO user_tokens(token_hash, kind, user_id, payload, expires, used_at) VALUES (?, ?, ?, ?, ?, ?)",
			t.TokenHash, string(t.Kind), nullID(t.UserID), nullString(t.Payload), ms(t.Expires), nullTime(t.UsedAt))
		if err != nil && isConstraint(err) {
			return fmt.Errorf("%w: token exists or user missing", store.ErrConflict)
		}
		return err
	})
}

// ConsumeToken marks an unused, unexpired token as used and returns it.
func (u users) ConsumeToken(ctx context.Context, hash []byte, kind domain.TokenKind, now time.Time) (domain.UserToken, error) {
	var t domain.UserToken
	err := u.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		var user sql.NullInt64
		var payload sql.NullString
		var expires, used int64
		err := tx.QueryRowContext(ctx, `UPDATE user_tokens SET used_at = ? WHERE token_hash = ? AND kind = ? AND used_at IS NULL AND expires > ?
			RETURNING token_hash, kind, user_id, payload, expires, used_at`, ms(now), hash, string(kind), ms(now)).
			Scan(&t.TokenHash, &t.Kind, &user, &payload, &expires, &used)
		if err != nil {
			return notFound(err)
		}
		t.UserID, t.Payload, t.Expires = user.Int64, payload.String, fromMs(expires)
		at := fromMs(used)
		t.UsedAt = &at
		return nil
	})
	return t, err
}

// PeekToken returns an unused, unexpired token without marking it used.
func (u users) PeekToken(ctx context.Context, hash []byte, kind domain.TokenKind, now time.Time) (domain.UserToken, error) {
	var t domain.UserToken
	var user sql.NullInt64
	var payload sql.NullString
	var expires int64
	err := u.d.db.QueryRowContext(ctx, `SELECT token_hash, kind, user_id, payload, expires FROM user_tokens
		WHERE token_hash = ? AND kind = ? AND used_at IS NULL AND expires > ?`, hash, string(kind), ms(now)).
		Scan(&t.TokenHash, &t.Kind, &user, &payload, &expires)
	if err != nil {
		return domain.UserToken{}, notFound(err)
	}
	t.UserID, t.Payload, t.Expires = user.Int64, payload.String, fromMs(expires)
	return t, nil
}

// DeleteTokens removes every token of kind of the user.
func (u users) DeleteTokens(ctx context.Context, userID int64, kind domain.TokenKind) (int64, error) {
	var n int64
	err := u.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM user_tokens WHERE user_id = ? AND kind = ?", userID, string(kind))
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func scanUser(r scanner) (domain.User, error) {
	var x domain.User
	var pw, key sql.NullString
	var paid int
	var prop string
	var maxCh, maxBd, maxNtf, lastLogin sql.NullInt64
	var created int64
	var role, state string
	err := r.Scan(&x.ID, &x.Email, &x.Name, &pw, &role, &state, &key, &paid, &prop, &maxCh, &maxBd, &maxNtf, &x.Locale, &created, &lastLogin)
	if err != nil {
		return x, notFound(err)
	}
	x.PasswordHash, x.UserKey, x.Paid = pw.String, key.String, paid != 0
	x.Role, x.State = domain.Role(role), domain.UserState(state)
	x.Created = fromMs(created)
	if err := json.Unmarshal([]byte(prop), &x.Prop); err != nil {
		return x, fmt.Errorf("sqlite: users.prop: %w", err)
	}
	x.MaxCh, x.MaxBd, x.MaxNtf = nullInt(maxCh), nullInt(maxBd), nullInt(maxNtf)
	x.LastLogin = timePtr(lastLogin)
	return x, nil
}

func nullInt(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

type sessions struct{ d *DB }

const sessionCols = "id_hash, user_id, kind, board_id, created, last_seen, expires, ip, ua"

func (s sessions) Create(ctx context.Context, x domain.Session) error {
	kind := x.Kind
	if kind == "" {
		kind = domain.SessionFull
	}
	return s.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO sessions("+sessionCols+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
			x.IDHash, nullID(x.UserID), string(kind), nullID(x.BoardID), ms(x.Created), ms(x.LastSeen), ms(x.Expires), nullString(x.IP), nullString(x.UA))
		if err != nil && isConstraint(err) {
			return fmt.Errorf("%w: session exists or its user or board is missing", store.ErrConflict)
		}
		return err
	})
}

func (s sessions) Get(ctx context.Context, idHash []byte) (domain.Session, error) {
	return scanSession(s.d.db.QueryRowContext(ctx, "SELECT "+sessionCols+" FROM sessions WHERE id_hash = ?", idHash))
}

func (s sessions) Touch(ctx context.Context, idHash []byte, lastSeen, expires time.Time) error {
	return s.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		return mustAffect(tx.ExecContext(ctx, "UPDATE sessions SET last_seen = ?, expires = ? WHERE id_hash = ?", ms(lastSeen), ms(expires), idHash))
	})
}

func (s sessions) Delete(ctx context.Context, idHash []byte) error {
	return s.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE id_hash = ?", idHash)
		return err
	})
}

func (s sessions) ListByUser(ctx context.Context, userID int64) ([]domain.Session, error) {
	rows, err := s.d.db.QueryContext(ctx, "SELECT "+sessionCols+" FROM sessions WHERE user_id = ? ORDER BY created, id_hash", userID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []domain.Session{}
	for rows.Next() {
		x, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// ListByBoard returns the kiosk-link sessions of the board, oldest first.
func (s sessions) ListByBoard(ctx context.Context, boardID int64) ([]domain.Session, error) {
	rows, err := s.d.db.QueryContext(ctx, "SELECT "+sessionCols+" FROM sessions WHERE board_id = ? AND kind = ? ORDER BY created, rowid",
		boardID, string(domain.SessionKioskLink))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []domain.Session{}
	for rows.Next() {
		x, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s sessions) DeleteByUser(ctx context.Context, userID int64, except []byte) (int64, error) {
	var n int64
	err := s.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		q, args := "DELETE FROM sessions WHERE user_id = ?", []any{userID}
		if except != nil {
			q += " AND id_hash <> ?"
			args = append(args, except)
		}
		res, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}

func scanSession(r scanner) (domain.Session, error) {
	var x domain.Session
	var user, board sql.NullInt64
	var ip, ua sql.NullString
	var kind string
	var created, seen, expires int64
	if err := r.Scan(&x.IDHash, &user, &kind, &board, &created, &seen, &expires, &ip, &ua); err != nil {
		return x, notFound(err)
	}
	x.UserID, x.BoardID, x.Kind = user.Int64, board.Int64, domain.SessionKind(kind)
	x.Created, x.LastSeen, x.Expires = fromMs(created), fromMs(seen), fromMs(expires)
	x.IP, x.UA = ip.String, ua.String
	return x, nil
}
