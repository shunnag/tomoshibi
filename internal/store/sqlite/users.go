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

type users struct{ d *DB }

const userCols = "id, email, name, password_hash, role, state, user_key, paid, prop, max_ch, max_bd, max_ntf, locale, created, last_login"

func (u users) Create(ctx context.Context, c store.UserCreate) (domain.User, error) {
	tx, err := u.d.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.User{}, err
	}
	defer func() { _ = tx.Rollback() }()
	id, err := u.d.pickID(ctx, tx, "user", c.ID)
	if err != nil {
		return domain.User{}, err
	}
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
	propJSON, _ := json.Marshal(prop)
	var pw, key any
	if c.PasswordHash != "" {
		pw = c.PasswordHash
	}
	if c.UserKey != "" {
		key = c.UserKey
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO users(id, email, name, password_hash, role, state, user_key, paid, prop, locale, created)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, c.Email, c.Name, pw, string(role), string(state), key, b2i(c.Paid), string(propJSON), locale, ms(c.Now))
	if err != nil {
		if isConstraint(err) {
			return domain.User{}, fmt.Errorf("%w: user id, e-mail or user key in use", store.ErrConflict)
		}
		return domain.User{}, err
	}
	if err := tx.Commit(); err != nil {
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

func (u users) ByUserKey(ctx context.Context, key string) (domain.User, error) {
	if key == "" {
		return domain.User{}, store.ErrNotFound
	}
	return scanUser(u.d.db.QueryRowContext(ctx, "SELECT "+userCols+" FROM users WHERE user_key = ?", key))
}

func (u users) Count(ctx context.Context) (int64, error) {
	var n int64
	err := u.d.db.QueryRowContext(ctx, "SELECT count(*) FROM users").Scan(&n)
	return n, err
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
	if lastLogin.Valid {
		t := fromMs(lastLogin.Int64)
		x.LastLogin = &t
	}
	return x, nil
}

func nullInt(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}
