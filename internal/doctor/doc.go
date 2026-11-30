// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package doctor implements "tomoshibi doctor" (local diagnostics: ports,
// what the original host name resolves to, clock, disk, data directory,
// permissions; DESIGN 17.3) and "tomoshibi probe <url>", which replays the
// device requests of compat-tests over raw sockets against a deployment and
// prints a pass/fail table (DESIGN 8.5). Milestone M1 (W10, basic) and M5
// (P5, complete).
//
// Dependency direction: imports config and compat-tests/runner/vector.
package doctor
