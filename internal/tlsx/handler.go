// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package tlsx

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// ChallengePrefix is the path prefix of ACME HTTP-01 challenges.
const ChallengePrefix = "/.well-known/acme-challenge/"

// Exempt reports whether a request for path is outside the HTTPS rules of
// the web UI: it is never redirected to https and never gets HSTS. Exempt
// are the device API (/api/v2 and below, also behind extra leading
// slashes; devices do not follow redirects, SPEC T1), ACME HTTP-01
// challenges (answered on plain HTTP) and /healthz (probes and the
// container health check). The native API (/api/t1) is not: its logins
// would set a session cookie without Secure on plain HTTP.
func Exempt(path string) bool {
	p := "/" + strings.TrimLeft(path, "/")
	return p == "/api/v2" || strings.HasPrefix(p, "/api/v2/") || strings.HasPrefix(path, ChallengePrefix) || p == "/healthz"
}

// RedirectLocation returns the https URL a plain-HTTP request for the web
// UI is redirected to: the host of publicURL when that is an https URL,
// otherwise the host the request named without its port (the TLS port
// seen by clients is 443 when the plain one is 80, also when a container
// maps them to other ports inside). ok is false when the request names no
// usable host.
func RedirectLocation(r *http.Request, publicURL *url.URL) (loc string, ok bool) {
	host := ""
	if publicURL != nil && publicURL.Scheme == "https" && publicURL.Host != "" {
		host = publicURL.Host
	} else {
		host = r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
		if !validHost(host) {
			return "", false
		}
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
	}
	return "https://" + host + r.URL.RequestURI(), true
}

// validHost accepts host names and IP address literals (no port, user
// information, path or spaces).
func validHost(h string) bool {
	if h == "" || len(h) > 253 {
		return false
	}
	for i := 0; i < len(h); i++ {
		c := h[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '-', c == '_', c == ':':
		default:
			return false
		}
	}
	return true
}

// Handler returns next behind the HTTPS rules of the web UI. It tells TLS
// requests by r.TLS, which the caller must set for connections that
// net/http does not recognise as TLS (internal/app does: the wire layer
// sits on the plaintext side of the TLS connection). Requests that Exempt
// covers pass unchanged, apart from ACME challenges.
//
// Plain HTTP: in acme mode, ACME HTTP-01 challenges are answered; with
// RedirectUI, every other request is answered 308 (method and body kept)
// to RedirectLocation. HTTPS: with HSTS, responses carry HSTSValue.
// publicURL is server.public_url ("" while unset).
//
// Mount it only behind the /api/v2 dispatch (wire.Dispatch), so that no
// device request can reach it.
func (s *Server) Handler(next http.Handler, publicURL string) http.Handler {
	var pub *url.URL
	if u, err := url.Parse(publicURL); err == nil && u.Scheme == "https" && u.Host != "" {
		pub = u
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil {
			if s.acmeHTTP != nil && strings.HasPrefix(r.URL.Path, ChallengePrefix) {
				// autocert's host policy compares host names; the request
				// names the port when the CA validates on another one.
				r2 := r.WithContext(r.Context())
				if h, _, err := net.SplitHostPort(r2.Host); err == nil {
					r2.Host = h
				}
				s.acmeHTTP.ServeHTTP(w, r2)
				return
			}
			if s.cfg.RedirectUI && !Exempt(r.URL.Path) {
				if loc, ok := RedirectLocation(r, pub); ok {
					w.Header().Set("Cache-Control", "no-store")
					http.Redirect(w, r, loc, http.StatusPermanentRedirect)
					return
				}
			}
		} else if s.cfg.HSTS && !Exempt(r.URL.Path) {
			w.Header().Set("Strict-Transport-Security", HSTSValue)
		}
		next.ServeHTTP(w, r)
	})
}
