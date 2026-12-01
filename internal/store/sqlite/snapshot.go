// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ErrSecretsRequired: a snapshot holds data sealed with secrets.key (SMTP
// password, notification targets) but no secrets.key came with it
// (last-data: the restore command explains what to do).
var ErrSecretsRequired = fmt.Errorf("sqlite: snapshot contains encrypted data and requires %s", SecretsName)

// --- last-data: restore ---

// StoredSetting reads the stored value (JSON) of a runtime setting from the
// database in dir without opening the store: read-only, without migrating
// it or taking the directory lock. ok is false when the setting is not
// stored. The restore command reads backup.dir of the instance that it
// replaces with it (it holds the directory lock, so no server writes).
// Without a write-ahead log the file is read as immutable, which creates
// no -wal or -shm file beside it.
func StoredSetting(ctx context.Context, dir, key string) (value string, ok bool, err error) {
	path := filepath.Join(dir, FileName)
	params := "?mode=ro&immutable=1"
	if _, err := os.Lstat(path + "-wal"); err == nil {
		params = "?mode=ro"
	}
	db, err := sql.Open("sqlite", fileURI(path)+params)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = db.Close() }()
	err = db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return value, err == nil, err
}

// --- end last-data ---

// CheckSnapshot checks a staged VACUUM INTO snapshot before Open can initialize
// an empty database, migrate its schema, or generate a replacement secrets.key.
func CheckSnapshot(ctx context.Context, dir string) error {
	// SQLite skips some integrity checks on read-only databases. Check the
	// private staged copy in read/write mode, requiring the file to exist.
	db, err := sql.Open("sqlite", fileURI(filepath.Join(dir, FileName))+"?mode=rw")
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	var result string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&result); err != nil {
		return fmt.Errorf("sqlite: integrity_check: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("sqlite: integrity_check: %s", result)
	}
	var version int
	if err := db.QueryRowContext(ctx, "SELECT MAX(version) FROM schema_migrations").Scan(&version); err != nil {
		return fmt.Errorf("sqlite: read snapshot schema version: %w", err)
	}
	if version < 1 {
		return fmt.Errorf("sqlite: invalid snapshot schema version %d", version)
	}
	if latest := LatestVersion(); version > latest {
		return fmt.Errorf("sqlite: database schema %d is newer than this binary (%d)", version, latest)
	}
	info, err := os.Stat(filepath.Join(dir, SecretsName))
	if err == nil {
		if info.Size() != secretLen {
			return fmt.Errorf("sqlite: %s holds %d bytes, want %d", SecretsName, info.Size(), secretLen)
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// Lookup MACs can be rebuilt. Only sealed settings and notification
	// parameters need the original key (legacy plaintext settings do not).
	var encrypted bool
	err = db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM notify_targets WHERE length(param_enc) > 0)
		OR EXISTS (SELECT 1 FROM settings WHERE key = 'smtp.password' AND json_extract(value, '$') GLOB 'sealed:v1:*')`).Scan(&encrypted)
	if err != nil {
		return fmt.Errorf("sqlite: check encrypted data: %w", err)
	}
	if encrypted {
		return ErrSecretsRequired
	}
	return nil
}
