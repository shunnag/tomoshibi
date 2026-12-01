// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"net/http"

	"github.com/shunnag/tomoshibi/internal/tlsx"
	"github.com/shunnag/tomoshibi/internal/wire"
)

// withTLS puts the HTTPS rules of the web UI (tlsx.Server.Handler: ACME
// HTTP-01, the redirect of plain-HTTP UI requests, HSTS) in front of next,
// the handler of everything but /api/v2: wire.Dispatch routes /api/v2
// before it, so device requests never see these rules. Requests from TLS
// connections get Request.TLS here (Guard.Secure, the redirect and HSTS
// decide by it), because the wire layer hides the TLS connection from
// net/http. t is nil while TLS is off.
func withTLS(next http.Handler, t *tlsx.Server, publicURL string) http.Handler {
	if t != nil {
		next = t.Handler(next, publicURL)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil {
			if st := wire.TLSFromContext(r.Context()); st != nil {
				r = r.WithContext(r.Context())
				r.TLS = st
			}
		}
		next.ServeHTTP(w, r)
	})
}
