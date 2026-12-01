// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package domain holds the store-independent data types of Tomoshibi: users,
// channels, points, boards, charts, monitors, notification targets and the
// small value types around them. It contains no behaviour beyond trivial
// helpers, performs no I/O and imports only the standard library.
//
// Dependency direction: every other internal package may import domain;
// domain imports nothing from this module.
//
// Owner rules: frozen in M0 together with internal/store. Adding a field is
// an orchestrator decision because it touches the schema, the store contract
// and the conformance suite at once.
//
// Conventions: data-point timestamps (Point.Created, Point.Received) are
// int64 epoch milliseconds UTC because they span years 0001-9999 and must
// round-trip exactly; metadata timestamps are time.Time in UTC. Identifiers
// are int64 (JSON strings of digits on /api/v2, numbers on /api/t1).
package domain
