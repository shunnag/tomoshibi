// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package sqlite is the SQLite engine of internal/store (DESIGN 9.1): one
// database file <data>/tomoshibi.db in WAL mode, driven by the pure-Go
// driver modernc.org/sqlite, with forward-only migrations embedded from
// migrations/.
//
// M0 state: Open, the migrations, id allocation and the methods exercised
// by the storetest skeleton are implemented; every other method returns
// store.ErrNotImplemented. Milestone M1 (work package W5) completes the
// engine: the single writer goroutine with group commit, the read pool,
// the lock file, every remaining method, and the full storetest suite.
//
// Owner rules: one implementer at a time; only this package (and other
// store engines) may contain SQL. A released migration file never changes.
// Dependency direction: imports domain and store only.
package sqlite
