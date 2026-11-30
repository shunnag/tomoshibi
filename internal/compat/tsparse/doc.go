// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package tsparse implements the timestamp grammar of SPEC 1.3 C1-C11 and
// the read selectors of 1.7: epoch numbers (milliseconds, or seconds with
// the "time" flag), digit strings, ISO-8601 / RFC 3339 forms with T or space,
// attached or space-separated offsets, lenient one-digit fields and "/"
// separators, date-only values, 1-9 fractional digits truncated to
// milliseconds, and the zone rules of zone-less forms (instance zone, UTC,
// per-channel override C5a, compat.zoneless_t).
//
// M0 state: signatures and a test skeleton; implemented in M1 (W3c). Pure,
// no I/O; standard library (time/tzdata is embedded by the binary).
package tsparse
