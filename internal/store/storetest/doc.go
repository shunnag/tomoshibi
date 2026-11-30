// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package storetest is the conformance suite every store engine must pass
// (DESIGN 9.4). An engine's own test calls Run with a function that opens a
// fresh, empty store.
//
// Every case is written (M1, work package W4); none is skipped. The suite
// runs against the SQLite engine on a temporary directory (the in-memory
// engine is deferred). Point cases live in points.go, the other object
// groups in objects.go; the cases slice in storetest.go names each case
// with the SPEC rule it checks.
//
// Owner rules: the orchestrator owns the list of cases; an implementer fills
// in skipped cases and may add cases, but never weakens an assertion to make
// an engine pass.
package storetest
