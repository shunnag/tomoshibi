// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package httpx

import (
	"net/http"
	"net/url"
	"strings"
)

// RequestHeader is the header every state-changing native-API request must
// carry with the value "1" (DESIGN 10.2). Browsers cannot add it to a
// cross-origin request without a CORS preflight, which /api/t1 never
// grants.
const RequestHeader = "X-Tomoshibi-Request"

// Guard enforces the request rules of DESIGN 10.2 and 11.2 on
// state-changing methods (POST, PUT, PATCH, DELETE):
//
//   - the header X-Tomoshibi-Request: 1;
//   - Origin, when sent, equal to the canonical origin (server.public_url)
//     or, while that is unset, to the request's own scheme and host;
//   - otherwise Sec-Fetch-Site, when sent, equal to "same-origin";
//   - a body only as application/json.
//
// A request that carries neither Origin nor Sec-Fetch-Site does not come
// from a browser (every current browser sends one of them on such
// requests) and cannot be a cross-site forgery; it is allowed when the
// header rule holds. Safe methods pass unchanged. Every answer gets the
// no-store and nosniff headers.
type Guard struct {
	// PublicURL is server.public_url; nil while unset.
	PublicURL *url.URL
	// Multipart reports the requests that may carry a multipart/form-data
	// body instead of JSON (file uploads of the data import); the header
	// and origin rules apply to them unchanged. nil = none.
	Multipart func(*http.Request) bool
}

// Wrap returns next behind the guard.
func (g Guard) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if detail := g.check(r); detail != "" {
			WriteProblem(w, NewProblem(http.StatusForbidden, CodeForbidden, detail))
			return
		}
		if hasBody(r) && !isJSON(r) && !g.multipartAllowed(r) {
			Error(w, r, errUnsupportedMediaType)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// multipartAllowed reports whether r is a multipart upload on a route
// that accepts one.
func (g Guard) multipartAllowed(r *http.Request) bool {
	return g.Multipart != nil && isMultipart(r) && g.Multipart(r)
}

// check returns why a state-changing request is refused, or "".
func (g Guard) check(r *http.Request) string {
	if r.Header.Get(RequestHeader) != "1" {
		return "missing header " + RequestHeader + ": 1"
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		if !strings.EqualFold(origin, g.origin(r)) {
			return "cross-origin request"
		}
		return ""
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		return "cross-site request"
	}
	return ""
}

// origin is the origin the browser must be on.
func (g Guard) origin(r *http.Request) string {
	if g.PublicURL != nil && g.PublicURL.Host != "" {
		return g.PublicURL.Scheme + "://" + g.PublicURL.Host
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// Secure reports whether cookies must carry the Secure attribute: the
// request arrived over TLS or the canonical origin is https.
func (g Guard) Secure(r *http.Request) bool {
	return r.TLS != nil || g.PublicURL != nil && g.PublicURL.Scheme == "https"
}
