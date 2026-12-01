// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package store defines the persistence contract of Tomoshibi: the Store
// interface, its grouped sub-interfaces and the request types they take.
// Concrete engines live in sub-packages (store/sqlite; PostgreSQL is
// deferred) and are verified by the conformance suite store/storetest.
//
// Frozen in M0. Changing a signature is an orchestrator decision.
//
// Rules for every engine:
//
//   - Only internal/store/... contains SQL. Signatures carry domain types and
//     plain Go values, never database types.
//   - Every method is atomic on its own. No general transaction API is
//     exposed; each multi-object rule that needs atomicity is one method:
//     Channels.Create (channel + default board + link), Points.Ingest
//     (points + day counter + lastpost + lastdata + interval timer + daily
//     cap), Boards.EnsureDefault, Boards.GenerateDefaultCharts,
//     Boards.Repoint, Boards.SetLayout, Users.ConsumeToken, Users.Delete
//     (cascade), Imports.Rollback. A new rule of that kind needs a new
//     method, added by the orchestrator.
//   - Native ids of channels, boards, charts, users and notification targets
//     start at the native start (ids.native_start, default 1,000,000), count
//     upward per kind, are never reused and skip ids taken by imports. A
//     create request with a non-zero ID is an import with that id and fails
//     with ErrConflict when the id is taken; nothing is renumbered (SPEC
//     1.2, 2.11, C-34).
//   - Points are returned newest first (created DESC, seq DESC) by Query and
//     oldest first (created ASC, seq ASC) by Scan (SPEC R1, 4.8).
//   - Errors: ErrNotFound, ErrConflict, ErrQuota (wrapped in *QuotaError)
//     are part of the contract; anything else is an internal failure.
//     ErrNotImplemented marks M0 stubs and must not remain after M1.
//
// Dependency direction: store imports domain only; core, api, compat and
// cmd import store. Nothing in store imports core, compat, wire or api.
//
// docs/dev/store-contract.md maps every method to the SPEC rule or endpoint
// that needs it.
package store
