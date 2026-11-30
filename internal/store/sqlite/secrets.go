// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// SecretsName is the per-instance secret inside the data directory: 32
// random bytes, mode 0600, created on the first start. It keys the lookup
// hashes of user keys and board view tokens. It is not needed to read
// the data: the keys themselves stay in the database, and when the file
// is lost or replaced the hashes are rebuilt from them at the next start
// (reconcileMACs). It also keys the encryption at rest of notification
// target parameters and secret settings (SubKey); those cannot be
// rebuilt, so with a lost or replaced file they must be entered again
// (backups keep the file).
const SecretsName = "secrets.key"

const secretLen = 32

// loadSecret reads <dir>/secrets.key, creating it when it does not exist.
func loadSecret(dir string) ([]byte, error) {
	path := filepath.Join(dir, SecretsName)
	b, err := os.ReadFile(path)
	if err == nil {
		if len(b) != secretLen {
			return nil, fmt.Errorf("sqlite: %s holds %d bytes, want %d; remove it to have a new one made", path, len(b), secretLen)
		}
		return b, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("sqlite: read %s: %w", path, err)
	}
	b = make([]byte, secretLen)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, fmt.Errorf("sqlite: create %s: %w", path, err)
	}
	_, err = f.Write(b)
	err = errors.Join(err, f.Sync(), f.Close())
	if err != nil {
		_ = os.Remove(path)
		return nil, fmt.Errorf("sqlite: write %s: %w", path, err)
	}
	return b, nil
}

// Lookup hash kinds (domain separation of the HMAC input).
const (
	macUserKey   = "user_key"
	macViewToken = "view_token"
	macCheck     = "check"
)

// SubKey derives a 32-byte key for one purpose from the instance secret
// (HMAC-SHA-256 with its own domain separation), for example the key that
// encrypts runtime settings marked Secret (smtp.password, DESIGN 11.4) or
// the one of notification target parameters.
// It changes when secrets.key is replaced; values sealed with the old key
// can then no longer be opened and must be entered again.
func (d *DB) SubKey(purpose string) []byte {
	return d.lookupMAC("subkey", purpose)
}

// lookupMAC is the lookup hash of a secret value: HMAC-SHA-256 keyed with
// the instance secret over kind, a zero byte and the value. Rows are found
// by an index on it and confirmed with keyMatches; no index or comparison
// on the plain value is involved in a lookup.
func (d *DB) lookupMAC(kind, value string) []byte {
	m := hmac.New(sha256.New, d.secret)
	m.Write([]byte(kind))
	m.Write([]byte{0})
	m.Write([]byte(value))
	return m.Sum(nil)
}

// nullMAC is the lookup hash of value, or NULL for an empty value.
func (d *DB) nullMAC(kind, value string) any {
	if value == "" {
		return nil
	}
	return d.lookupMAC(kind, value)
}

// keyMatches compares a presented secret with the stored one in constant
// time (only the length is not hidden).
func keyMatches(presented, stored string) bool {
	return stored != "" && subtle.ConstantTimeCompare([]byte(presented), []byte(stored)) == 1
}

// macCheckName is the instance_meta row that records which secret the
// lookup hashes were made with.
const macCheckName = "lookup_mac_check"

// reconcileMACs makes the lookup hashes match the current instance secret:
// when instance_meta does not record the secret's check value (first run
// after migration 0002, or a new secrets.key), every hash is rebuilt from
// the stored keys and the check value is recorded. Otherwise it only reads
// one row.
func (d *DB) reconcileMACs(ctx context.Context, tx *sql.Tx) error {
	want := d.lookupMAC(macCheck, "tomoshibi lookup hashes")
	var have []byte
	err := tx.QueryRowContext(ctx, "SELECT value FROM instance_meta WHERE name = ?", macCheckName).Scan(&have)
	switch {
	case err == nil && hmac.Equal(have, want):
		return nil
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return err
	}
	for _, t := range []struct{ table, key, mac, kind string }{
		{"users", "user_key", "user_key_mac", macUserKey},
		{"boards", "view_token", "view_token_mac", macViewToken},
	} {
		if _, err := tx.ExecContext(ctx, "UPDATE "+t.table+" SET "+t.mac+" = NULL"); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT id, "+t.key+" FROM "+t.table+" WHERE "+t.key+" IS NOT NULL AND "+t.key+" <> ''")
		if err != nil {
			return err
		}
		type row struct {
			id  int64
			key string
		}
		var all []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.id, &r.key); err != nil {
				_ = rows.Close()
				return err
			}
			all = append(all, r)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		for _, r := range all {
			if _, err := tx.ExecContext(ctx, "UPDATE "+t.table+" SET "+t.mac+" = ? WHERE id = ?", d.lookupMAC(t.kind, r.key), r.id); err != nil {
				return err
			}
		}
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO instance_meta(name, value) VALUES (?, ?) ON CONFLICT(name) DO UPDATE SET value = excluded.value",
		macCheckName, want)
	return err
}
