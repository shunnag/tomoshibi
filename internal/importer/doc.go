// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package importer brings existing data into an instance (DESIGN 14):
// channel, key, board and chart manifests with chosen ids (SPEC 2.11, C-34,
// conflicts rejected, nothing renumbered), CSV files in every dialect the
// original export produced, JSON arrays of the read API, Tomoshibi's own
// exports, preview, idempotence by SHA-256 and rollback by batch. Imports
// bypass limits, the day counter, monitors and lastpost. Milestone M2 (A5).
//
// Deferred: adopt mode (the list of devices knocking for unknown channels).
// Dependency direction: imports core, store (interfaces), domain,
// compat/tsparse.
package importer
