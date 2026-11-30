// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/shunnag/tomoshibi/internal/store"

	_ "modernc.org/sqlite" // database/sql driver "sqlite"
)

// FileName is the database file inside the data directory.
const FileName = "tomoshibi.db"

// DefaultNativeStart is the default of ids.native_start (SPEC 1.2, C-34).
const DefaultNativeStart = 1_000_000

// Options configure Open.
type Options struct {
	// Dir is the data directory; the database is Dir/tomoshibi.db.
	Dir string
	// NativeStart is the first natively allocated id (0 = default).
	NativeStart int64
	// Synchronous is "normal" (default) or "full".
	Synchronous string
}

// DB is an open SQLite store. It implements store.Store.
type DB struct {
	db          *sql.DB
	path        string
	nativeStart atomic.Int64
}

var _ store.Store = (*DB)(nil)

// Open opens (creating if needed) the database in o.Dir and applies all
// pending migrations.
func Open(ctx context.Context, o Options) (*DB, error) {
	if o.Dir == "" {
		return nil, errors.New("sqlite: empty data directory")
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("sqlite: create data directory: %w", err)
	}
	sync := "NORMAL"
	if o.Synchronous == "full" {
		sync = "FULL"
	}
	path := filepath.Join(o.Dir, FileName)
	q := url.Values{}
	for _, p := range []string{
		"busy_timeout(5000)", "foreign_keys(1)", "journal_mode(WAL)", "synchronous(" + sync + ")",
		"journal_size_limit(67108864)", "cache_size(-32000)", "temp_store(MEMORY)",
	} {
		q.Add("_pragma", p)
	}
	q.Set("_txlock", "immediate")
	sqldb, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	// M0: one connection serialises every statement. W5 replaces this with
	// a dedicated writer goroutine (group commit) and a read-only pool.
	sqldb.SetMaxOpenConns(1)
	d := &DB{db: sqldb, path: path}
	n := o.NativeStart
	if n <= 0 {
		n = DefaultNativeStart
	}
	d.nativeStart.Store(n)
	if err := d.migrate(ctx); err != nil {
		_ = sqldb.Close()
		return nil, err
	}
	return d, nil
}

// Path returns the database file path.
func (d *DB) Path() string { return d.path }

// Close implements store.Store.
func (d *DB) Close() error { return d.db.Close() }

// Users implements store.Store.
func (d *DB) Users() store.Users { return users{d} }

// Sessions implements store.Store.
func (d *DB) Sessions() store.Sessions { return sessions{d} }

// Channels implements store.Store.
func (d *DB) Channels() store.Channels { return channels{d} }

// Points implements store.Store.
func (d *DB) Points() store.Points { return points{d} }

// Boards implements store.Store.
func (d *DB) Boards() store.Boards { return boards{d} }

// Monitors implements store.Store.
func (d *DB) Monitors() store.Monitors { return monitors{d} }

// Notify implements store.Store.
func (d *DB) Notify() store.Notify { return notify{d} }

// Imports implements store.Store.
func (d *DB) Imports() store.Imports { return imports{d} }

// Settings implements store.Store.
func (d *DB) Settings() store.Settings { return settings{d} }

// Maintenance implements store.Store.
func (d *DB) Maintenance() store.Maintenance { return maintenance{d} }

func ms(t time.Time) int64 { return t.UnixMilli() }

func fromMs(v int64) time.Time { return time.UnixMilli(v).UTC() }

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// isConstraint reports whether err is an SQLite constraint violation.
func isConstraint(err error) bool {
	var ce interface{ Code() int }
	if errors.As(err, &ce) {
		return ce.Code()&0xff == 19 // SQLITE_CONSTRAINT and its extended codes
	}
	return false
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return store.ErrNotFound
	}
	return err
}
