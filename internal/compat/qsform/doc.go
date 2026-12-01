// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package qsform parses device query strings and form bodies (SPEC T12,
// 1.5 and 1.8).
//
// For credentials, callers try [Pair.Raw] first and [Pair.Value] second.
// Both preserve literal plus signs. For start, end and date, callers pass
// the raw value to [DecodeTime] so a literal plus becomes a space and an
// escaped plus stays a plus.
//
// [ParseForm] collects indexed point members into numeric order and keeps
// values as strings for the same ingest rules used for JSON bulk points.
package qsform
