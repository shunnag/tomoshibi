// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// --- last-auth ---

// ReapPendingUsers implements store.Maintenance.
func (m maintenance) ReapPendingUsers(ctx context.Context, createdBefore, now time.Time) (int64, error) {
	var n int64
	err := m.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id FROM users u
			WHERE state = 'pending' AND created < ? AND last_login IS NULL
			AND NOT EXISTS (SELECT 1 FROM user_tokens t WHERE t.user_id = u.id AND t.used_at IS NULL AND t.expires > ?)
			AND NOT EXISTS (SELECT 1 FROM channels WHERE user_id = u.id)
			AND NOT EXISTS (SELECT 1 FROM boards WHERE user_id = u.id)
			AND NOT EXISTS (SELECT 1 FROM charts WHERE user_id = u.id)
			AND NOT EXISTS (SELECT 1 FROM device_keys WHERE user_id = u.id)
			AND NOT EXISTS (SELECT 1 FROM notify_targets WHERE user_id = u.id)
			AND NOT EXISTS (SELECT 1 FROM import_batches WHERE user_id = u.id)`, ms(createdBefore), ms(now))
		if err != nil {
			return err
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return errors.Join(err, rows.Close())
			}
			ids = append(ids, id)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		for _, id := range ids {
			for _, stmt := range []string{
				"DELETE FROM sessions WHERE user_id = ?",
				"DELETE FROM user_tokens WHERE user_id = ?",
				"DELETE FROM users WHERE id = ?",
			} {
				if _, err := tx.ExecContext(ctx, stmt, id); err != nil {
					return err
				}
			}
		}
		n = int64(len(ids))
		return nil
	})
	return n, err
}

// --- end last-auth ---
