// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package obs holds observability helpers (DESIGN 17.3): slog setup,
// redaction of readKey, userKey, writeKey, password, email and token query
// values (S-02), the hand-written Prometheus text page for the optional
// admin listener, and the per-channel receive-log ring buffers.
// Milestone M2 (A7).
//
// Dependency direction: standard library and domain only.
package obs
