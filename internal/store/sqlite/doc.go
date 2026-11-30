// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package sqlite is the SQLite engine of internal/store (DESIGN 9.1): one
// database file <data>/tomoshibi.db in WAL mode, driven by the pure-Go
// driver modernc.org/sqlite, with forward-only migrations embedded from
// migrations/.
//
// Concurrency (DESIGN 9.1): every mutation is a closure run by one writer
// goroutine that owns the only writing connection. It takes whatever
// closures are queued (up to 500 points, never waiting for more), runs each
// under its own savepoint of one transaction and answers every caller after
// the commit, so a 200 on ingest means stored. Reads use a pool of
// query-only connections (Options.Readers, default 4). An OS lock on
// <data>/tomoshibi.lock keeps a second process out of the directory. Point
// sequence numbers are instance-wide, persisted in id_alloc as 'point_seq'.
// User keys and board view tokens are looked up by a keyed hash
// (HMAC-SHA-256 with the instance secret <data>/secrets.key, created on the
// first Open) and confirmed with a constant-time comparison; the hashes are
// rebuilt from the stored keys whenever the secret changes (secrets.go).
//
// Every store method is implemented; storetest passes in full. The quick
// performance check runs with TOMOSHIBI_PERF=1 (perf_test.go).
//
// Owner rules: one implementer at a time; only this package (and other
// store engines) may contain SQL. A released migration file never changes.
// Dependency direction: imports domain and store only.
package sqlite
