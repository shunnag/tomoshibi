// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
)

type settings struct{ d *DB }

func (s settings) All(ctx context.Context) ([]domain.Setting, error) {
	rows, err := s.d.db.QueryContext(ctx, "SELECT key, value, updated_at, updated_by FROM settings ORDER BY key")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []domain.Setting
	for rows.Next() {
		st, err := scanSetting(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

func (s settings) Get(ctx context.Context, key string) (domain.Setting, error) {
	row := s.d.db.QueryRowContext(ctx, "SELECT key, value, updated_at, updated_by FROM settings WHERE key = ?", key)
	st, err := scanSetting(row)
	return st, notFound(err)
}

func (s settings) Set(ctx context.Context, key, value string, by int64, at time.Time) error {
	return s.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO settings(key, value, updated_at, updated_by) VALUES (?, ?, ?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
			key, value, ms(at), nullID(by))
		return err
	})
}

func (s settings) Delete(ctx context.Context, key string) error {
	return s.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", key)
		return err
	})
}

type scanner interface{ Scan(dest ...any) error }

func scanSetting(r scanner) (domain.Setting, error) {
	var st domain.Setting
	var at int64
	var by sql.NullInt64
	if err := r.Scan(&st.Key, &st.Value, &at, &by); err != nil {
		return st, err
	}
	st.UpdatedAt, st.UpdatedBy = fromMs(at), by.Int64
	return st, nil
}
