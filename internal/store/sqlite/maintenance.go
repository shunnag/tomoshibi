// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite

import (
	"context"
	"fmt"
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

func (m maintenance) Snapshot(ctx context.Context, path string) error { return store.ErrNotImplemented }
func (m maintenance) Vacuum(ctx context.Context, pages int) error     { return store.ErrNotImplemented }
func (m maintenance) Stats(ctx context.Context) (store.Stats, error) {
	return store.Stats{}, store.ErrNotImplemented
}
func (m maintenance) ReapSessions(ctx context.Context, now time.Time) (int64, error) {
	return 0, store.ErrNotImplemented
}
func (m maintenance) ReapTokens(ctx context.Context, now time.Time) (int64, error) {
	return 0, store.ErrNotImplemented
}
