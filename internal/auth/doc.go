// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package auth implements accounts and sessions (DESIGN 11.2): argon2id
// password hashing (calibrated for a Raspberry Pi 4), password policy,
// server-side sessions stored as SHA-256 hashes, single-use tokens
// (activation, reset, invite, setup code), roles admin / member / viewer,
// login throttling without hard lockout, identical answers for known and
// unknown addresses (S-05), and kiosk links (DESIGN 11.5). Milestone M2 (A1),
// kiosk links M4 (G1); security review before release.
//
// Deferred: the legacy kiosk URL login (S-03) and its weak-password flag.
// Dependency direction: imports store (interfaces), domain, config and
// golang.org/x/crypto.
package auth
