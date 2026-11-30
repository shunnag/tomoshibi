// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package notify delivers notifications (DESIGN 13): the persistent outbox
// worker (three attempts with back-off, per-target rate cap), message
// templates in Japanese and English, and the outbound HTTP policy of S-12
// (http/https only, DNS resolved once and pinned, no redirects, 10 s timeout,
// 64 KiB response cap, loopback / link-local / metadata addresses always
// refused). Transports live in sub-packages slack, webhook, email and line.
// Milestone M4 (N2).
//
// Dependency direction: imports store (interfaces), domain, config,
// golang.org/x/net and github.com/wneessen/go-mail (email only).
package notify
