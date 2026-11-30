// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package tlsx provides the TLS modes off, acme (golang.org/x/crypto
// acme/autocert, HTTP-01 on our own port 80 and TLS-ALPN-01), files and
// selfsigned, with ALPN offering http/1.1 only (DESIGN 4, conflict 2). No
// HSTS is ever sent (S-08). Milestone M5 (P2).
//
// Dependency direction: imports config and golang.org/x/crypto.
package tlsx
