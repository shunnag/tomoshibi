// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package backup writes, lists, opens and deletes snapshots: a consistent
// copy of the database (VACUUM INTO) with tomoshibi.toml and secrets.key in
// one .tar.gz under backup.dir (default <data>/backups), files 0600, one
// at a time (DESIGN 9.5, 17.1).
//
// Deferred: the schedule and retention of automatic snapshots, restore
// into an empty data directory, engine-neutral dump/load, the export of
// everything a user owns and the disk-space fuse.
//
// Dependency direction: standard library only (the snapshot function is
// passed in).
package backup
