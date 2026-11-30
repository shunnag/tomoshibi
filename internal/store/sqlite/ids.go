// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite

import (
	"context"
	"database/sql"
	"fmt"
)

// idTables maps an allocation kind to its table.
var idTables = map[string]string{
	"channel": "channels",
	"board":   "boards",
	"chart":   "charts",
	"user":    "users",
	"notify":  "notify_targets",
}

// allocID returns the next native id of kind inside tx: the larger of the
// stored counter and the native start, skipping ids already taken (by
// imports). The counter moves past the returned id; ids are never reused.
func (d *DB) allocID(ctx context.Context, tx *sql.Tx, kind string) (int64, error) {
	table, ok := idTables[kind]
	if !ok {
		return 0, fmt.Errorf("sqlite: unknown id kind %q", kind)
	}
	var next int64
	err := tx.QueryRowContext(ctx, "SELECT next FROM id_alloc WHERE kind = ?", kind).Scan(&next)
	if err != nil && err != sql.ErrNoRows {
		return 0, err
	}
	if start := d.nativeStart.Load(); next < start {
		next = start
	}
	for {
		var one int
		err := tx.QueryRowContext(ctx, "SELECT 1 FROM "+table+" WHERE id = ?", next).Scan(&one)
		if err == sql.ErrNoRows {
			break
		}
		if err != nil {
			return 0, err
		}
		next++
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO id_alloc(kind, next) VALUES (?, ?) ON CONFLICT(kind) DO UPDATE SET next = excluded.next", kind, next+1); err != nil {
		return 0, err
	}
	return next, nil
}

// pickID returns want when it is non-zero (an import, checked for conflicts
// by the INSERT) or a newly allocated native id.
func (d *DB) pickID(ctx context.Context, tx *sql.Tx, kind string, want int64) (int64, error) {
	if want != 0 {
		if want < 0 || (kind == "channel" && want >= 1<<31) {
			return 0, fmt.Errorf("sqlite: %s id %d out of range", kind, want)
		}
		return want, nil
	}
	return d.allocID(ctx, tx, kind)
}
