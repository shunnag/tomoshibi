// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/shunnag/tomoshibi/internal/store"
)

type maintenance struct{ d *DB }

func (m maintenance) SchemaVersion(ctx context.Context) (int, error) {
	var v int
	err := m.d.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&v)
	return v, err
}

func (m maintenance) Ping(ctx context.Context) error {
	var one int
	return m.d.db.QueryRowContext(ctx, "SELECT 1").Scan(&one)
}

func (m maintenance) SetNativeStart(n int64) {
	if n > 0 {
		m.d.nativeStart.Store(n)
	}
}

func (m maintenance) QuickCheck(ctx context.Context) error {
	var res string
	if err := m.d.db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&res); err != nil {
		return err
	}
	if res != "ok" {
		return fmt.Errorf("sqlite: quick_check: %s", res)
	}
	return nil
}

// Snapshot writes a consistent copy of the database to path (which must not
// exist, or be an empty regular file, whose mode is kept) with VACUUM INTO
// on a connection of its own: in WAL mode the copy is one read transaction
// and does not hold up writers.
func (m maintenance) Snapshot(ctx context.Context, path string) error {
	// last-data: an empty file created beforehand (private mode) is taken;
	// VACUUM INTO itself refuses a file that is not empty.
	if fi, err := os.Stat(path); err == nil && (!fi.Mode().IsRegular() || fi.Size() != 0) {
		return fmt.Errorf("sqlite: snapshot target %s exists", path)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	db, err := sql.Open("sqlite", fileURI(m.d.path)+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	_, err = db.ExecContext(ctx, "VACUUM INTO ?", path)
	return err
}

// Vacuum returns up to pages free pages to the file system (0 = all).
func (m maintenance) Vacuum(ctx context.Context, pages int) error {
	stmt := "PRAGMA incremental_vacuum"
	if pages > 0 {
		stmt += "(" + strconv.Itoa(pages) + ")"
	}
	return m.d.writeRaw(ctx, func(ctx context.Context, c *sql.Conn) error {
		rows, err := c.QueryContext(ctx, stmt)
		if err != nil {
			return err
		}
		for rows.Next() {
		}
		return errors.Join(rows.Err(), rows.Close())
	})
}

func (m maintenance) Stats(ctx context.Context) (store.Stats, error) {
	var s store.Stats
	var pages, size int64
	if err := m.d.db.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pages); err != nil {
		return s, err
	}
	if err := m.d.db.QueryRowContext(ctx, "PRAGMA page_size").Scan(&size); err != nil {
		return s, err
	}
	s.SizeBytes = pages * size
	err := m.d.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM points), (SELECT count(*) FROM channels),
		(SELECT count(*) FROM users), (SELECT count(*) FROM boards)`).Scan(&s.Points, &s.Channels, &s.Users, &s.Boards)
	return s, err
}

// --- last-data ---

// LastArrival returns the largest channel_state.lastpost (0 = none).
func (m maintenance) LastArrival(ctx context.Context) (int64, error) {
	var last int64
	err := m.d.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(lastpost), 0) FROM channel_state").Scan(&last)
	return last, err
}

// jobMarkPrefix keeps the marks of the background jobs apart from the
// store's own rows of instance_meta (macCheckName).
const jobMarkPrefix = "job:"

// JobMark returns the instance_meta row job:<name>.
func (m maintenance) JobMark(ctx context.Context, name string) (int64, bool, error) {
	var v int64
	err := m.d.db.QueryRowContext(ctx, "SELECT value FROM instance_meta WHERE name = ?", jobMarkPrefix+name).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return v, err == nil, err
}

// SetJobMark writes the instance_meta row job:<name>.
func (m maintenance) SetJobMark(ctx context.Context, name string, v int64) error {
	return m.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO instance_meta(name, value) VALUES (?, ?) ON CONFLICT(name) DO UPDATE SET value = excluded.value",
			jobMarkPrefix+name, v)
		return err
	})
}

// --- end last-data ---

func (m maintenance) ReapSessions(ctx context.Context, now time.Time) (int64, error) {
	return m.deleteWhere(ctx, "DELETE FROM sessions WHERE expires <= ?", ms(now))
}

// ReapTokens removes expired and used tokens.
func (m maintenance) ReapTokens(ctx context.Context, now time.Time) (int64, error) {
	return m.deleteWhere(ctx, "DELETE FROM user_tokens WHERE expires <= ? OR used_at IS NOT NULL", ms(now))
}

func (m maintenance) deleteWhere(ctx context.Context, q string, args ...any) (int64, error) {
	var n int64
	err := m.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}
