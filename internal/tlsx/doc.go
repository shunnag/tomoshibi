// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package tlsx provides the TLS listener of the web UI and of HTTPS-capable
// device clients (DESIGN 4.2, milestone M5), in one of four modes
// (tls.mode):
//
//   - off (default): no TLS listener;
//   - acme: certificates from an ACME CA through
//     golang.org/x/crypto/acme/autocert, cached in <data>/acme (0700),
//     HTTP-01 answered on the plain listener (Handler) and TLS-ALPN-01 on
//     the TLS listener;
//   - files: a certificate and key from PEM files, re-read by Reload
//     (SIGHUP);
//   - selfsigned: an ECDSA P-256 certificate generated once into
//     <data>/tls, for LAN use.
//
// TLS 1.2 and later; ALPN offers http/1.1 only (plus acme-tls/1 in acme
// mode), because the wire layer serves HTTP/1.1 (DESIGN 4, conflict 2).
// Server.Listener puts TLS under the wire layer: internal/wire sees the
// plaintext, so /api/v2 behaves byte for byte as on plain HTTP.
//
// The plain listener always serves everything, /api/v2 included. Handler
// adds the optional HTTPS rules of the web UI: a 308 to https for
// plain-HTTP UI and native-API requests (tls.redirect_ui, default on;
// never /api/v2, ACME challenges or /healthz) and HSTS on those HTTPS
// responses (tls.hsts, default off, SPEC S-08).
//
// Dependency direction: imports golang.org/x/crypto and golang.org/x/net
// and the standard library only.
package tlsx
