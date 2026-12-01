// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package httpx

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/domain"
)

// Session cookie names (DESIGN 11.1): the __Host- prefix is used whenever
// the cookie is Secure; it pins the cookie to this host and path "/".
const (
	CookieName       = "tomoshibi_session"
	SecureCookieName = "__Host-tomoshibi_session"
)

// SessionResolver resolves a session token (auth.Service implements it).
type SessionResolver interface {
	Resolve(ctx context.Context, token string) (domain.Session, domain.User, error)
}

// Principal is the caller of a request.
type Principal struct {
	Actor   domain.Actor
	User    domain.User // zero for anonymous and kiosk-link callers
	Session domain.Session
	Token   string // the session token; "" when anonymous
}

type principalKey struct{}

type clientAddrKey struct{}

// WithClientAddr records the client address of every request for Source.
// resolve names it: wire.Proxies.ClientAddr gives the right-most
// X-Forwarded-For hop that is not a trusted proxy when the peer is one,
// and the peer otherwise. A nil resolve leaves Source on the direct peer.
func WithClientAddr(resolve func(*http.Request) string, next http.Handler) http.Handler {
	if resolve == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), clientAddrKey{}, resolve(r))))
	})
}

// WithSession resolves the session cookie of every request to a Principal
// (anonymous when there is none or it is no longer valid; an invalid
// cookie is cleared).
func WithSession(res SessionResolver, guard Guard, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := Principal{}
		if token := SessionToken(r, guard.Secure(r)); token != "" {
			sess, u, err := res.Resolve(r.Context(), token)
			switch {
			case err == nil:
				p = Principal{Session: sess, User: u, Token: token,
					Actor: domain.Actor{UserID: u.ID, Role: u.Role, Session: sess.Kind, BoardID: sess.BoardID}}
			case errors.Is(err, auth.ErrNoSession):
				ClearSessionCookie(w, guard.Secure(r))
			default:
				Error(w, r, err)
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey{}, p)))
	})
}

// PrincipalOf returns the caller of r (anonymous outside WithSession).
func PrincipalOf(r *http.Request) Principal {
	p, _ := r.Context().Value(principalKey{}).(Principal)
	return p
}

// RequireUser returns the logged-in user of a full session, or answers 401
// and returns false.
func RequireUser(w http.ResponseWriter, r *http.Request) (Principal, bool) {
	p := PrincipalOf(r)
	if p.Actor.UserID == 0 || p.Actor.Session != domain.SessionFull {
		Error(w, r, errUnauthenticated)
		return p, false
	}
	return p, true
}

// SessionToken returns the session cookie value of r, or "". secure is
// Guard.Secure(r), the rule that names the cookie when it is set: then
// only the __Host- form is read, because a plain-HTTP response for the
// same host can plant the un-prefixed cookie (an attacker's session) in
// the browser; otherwise the __Host- form first, then the plain one.
func SessionToken(r *http.Request, secure bool) string {
	names := []string{SecureCookieName, CookieName}
	if secure {
		names = names[:1]
	}
	for _, name := range names {
		if c, err := r.Cookie(name); err == nil && c.Value != "" {
			return c.Value
		}
	}
	return ""
}

// SetSessionCookie sends the session cookie: HttpOnly, SameSite=Lax, path
// "/", expiring at expires (the session's absolute end; the idle limit is
// enforced by the server); Secure with the __Host- name when secure.
func SetSessionCookie(w http.ResponseWriter, token string, now, expires time.Time, secure bool) {
	name := CookieName
	if secure {
		name = SecureCookieName
	}
	http.SetCookie(w, &http.Cookie{Name: name, Value: token, Path: "/", Expires: expires.UTC(),
		MaxAge: max(1, int(expires.Sub(now).Seconds())), HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode})
}

// ClearSessionCookie removes the session cookie.
func ClearSessionCookie(w http.ResponseWriter, secure bool) {
	name := CookieName
	if secure {
		name = SecureCookieName
	}
	http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode})
}

// Source is the client address of r for throttling and the session list:
// the address WithClientAddr recorded (trusted reverse proxies evaluated),
// or else the direct peer.
func Source(r *http.Request) string {
	if a, ok := r.Context().Value(clientAddrKey{}).(string); ok && a != "" {
		return a
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
