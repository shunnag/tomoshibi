// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package importer brings existing data into an instance (DESIGN 14):
// channel, key, board and chart manifests with chosen ids (SPEC 2.11, C-34,
// conflicts rejected, nothing renumbered), CSV files in every dialect the
// original export produced, JSON arrays of the read API, Tomoshibi's own
// exports, preview, idempotence by SHA-256 and rollback by batch. Imports
// bypass limits, the day counter, monitors and lastpost. Milestone M2 (A5).
//
// The channel import (planner, manifest reader and key rules) is shared by
// the command line ("tomoshibi channel create|import") and the admin
// import of the web UI.
//
// Deferred: adopt mode (the list of devices knocking for unknown channels).
// Dependency direction: imports config, store (interfaces), domain and the
// CSV dialect parser.
package importer
