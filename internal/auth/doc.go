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
// The throttles of logins, setup codes, sign-up and reset mail and kiosk
// exchanges key on the client's prefix: the /64 of an IPv6 address, the
// full IPv4 address. Past about 100 failed logins of one account, clients
// that have not started a session of the account before wait as well, at
// most a minute per attempt, while the count fades even as failures go on
// (the owner's known networks never wait, and redeeming a reset,
// activation or invitation link makes a network known). Sign-ups that
// were never activated are deleted once their links have expired
// (ReapPending).
//
// Deferred: the legacy kiosk URL login (S-03) and its weak-password flag.
// Dependency direction: imports store (interfaces), domain, config and
// golang.org/x/crypto.
package auth
