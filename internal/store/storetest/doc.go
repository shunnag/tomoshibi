// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package storetest is the conformance suite every store engine must pass
// (DESIGN 9.4). An engine's own test calls Run with a function that opens a
// fresh, empty store.
//
// M0 state: the suite is a skeleton. A few tests are real (schema, settings,
// users, channel creation with id allocation and the default board); the
// remaining cases are listed with t.Skip and the SPEC rule they will check,
// to be written in milestone M1 (work package W4) against the SQLite engine
// on a temporary directory (the in-memory engine is deferred).
//
// Owner rules: the orchestrator owns the list of cases; an implementer fills
// in skipped cases and may add cases, but never weakens an assertion to make
// an engine pass.
package storetest
