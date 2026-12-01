// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package backup writes, lists, opens, restores and deletes snapshots: a consistent
// copy of the database (VACUUM INTO) with tomoshibi.toml and secrets.key in
// one .tar.gz under backup.dir (default <data>/backups), files 0600, one
// at a time (DESIGN 9.5, 17.1).
//
// A backup needs the size of the database plus storage.min_free_bytes free
// in the backup directory's volume, removes what interrupted backups left
// and writes its snapshot 0600 (Rotate and RotateToFree delete scheduled
// backups beyond backup.keep_daily and backup.keep_weekly).
//
// Deferred: engine-neutral dump/load and the export of everything a user
// owns.
//
// Creation takes a snapshot function. Offline restore checks the
// destination first (empty, or a Tomoshibi data directory with --force,
// whose server lock it holds), bounds the members it unpacks, uses the
// SQLite store to verify the staged database, and carries backups/, acme/,
// tls/, tomoshibi.toml and the folder of a backup.dir within the data
// directory over from a replaced directory, trying every entry and
// reporting those it could not move (CarryError).
package backup
