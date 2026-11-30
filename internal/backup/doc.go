// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package backup implements snapshots (VACUUM INTO plus tomoshibi.toml and
// secrets.key in one .tar.gz), restore into an empty data directory,
// engine-neutral dump/load (NDJSON, gzip), export of everything a user owns,
// the retention pruner and the disk-space fuse (DESIGN 9.5, 17.1).
// Milestone M2 (A6).
//
// Dependency direction: imports store (interfaces), domain, config.
package backup
