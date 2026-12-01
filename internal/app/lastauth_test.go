// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// --- last-auth ---

// xff names the client behind the trusted proxy 127.0.0.1.
func xff(addr string) map[string]string { return map[string]string{"X-Forwarded-For": addr} }

// TestLoginBackstopBehindProxy: behind a trusted proxy, an attacker who
// takes a new /64 for every guess (the review's reproduction: 800 guesses,
// all 401) is stopped after about 100 failures of the account, while the
// owner, from the network of an earlier login, still logs in.
func TestLoginBackstopBehindProxy(t *testing.T) {
	e := newAdminEnvWith(t, func(o *Options) { o.TrustedProxies = []string{"127.0.0.1"} })
	e.client().expect("POST", "/api/t1/session", map[string]any{"email": "owner@example.invalid",
		"password": "correct horse battery"}, xff("2001:db8:aaaa:1::10"), 200)
	attacker := e.client()
	wrong, refused := 0, 0
	for i := range 200 {
		r := attacker.do("POST", "/api/t1/session", map[string]any{"email": "owner@example.invalid",
			"password": "guess " + fmt.Sprint(i)}, xff(fmt.Sprintf("2001:db8:%x::1", 0x100+i)))
		switch r.status {
		case 401:
			wrong++
		case 429:
			refused++
			if r.header.Get("Retry-After") == "" {
				t.Fatal("429 without Retry-After")
			}
		default:
			t.Fatalf("guess %d: %d %s", i, r.status, r.body)
		}
	}
	if refused == 0 || wrong > 110 {
		t.Fatalf("%d guesses answered 401 and %d refused; want about 100 guesses at most", wrong, refused)
	}
	attacker.expect("POST", "/api/t1/session", map[string]any{"email": "owner@example.invalid",
		"password": "correct horse battery"}, xff("2001:db8:ffff::1"), 429)
	e.client().expect("POST", "/api/t1/session", map[string]any{"email": "owner@example.invalid",
		"password": "correct horse battery"}, xff("2001:db8:aaaa:1::99"), 200)
}

// kioskLink makes a kiosk link of the default board of a new channel and
// returns the board id and the exchange path.
func kioskLink(t *testing.T, e *adminEnv) (int64, string) {
	t.Helper()
	var ch struct{ DefaultBoard int64 }
	e.owner.expect("POST", "/api/t1/channels", nil, nil, 201).json(t, &ch)
	var link struct{ URL string }
	e.owner.expect("POST", fmt.Sprintf("/api/t1/boards/%d/kiosk-links", ch.DefaultBoard), nil, nil, 201).json(t, &link)
	return ch.DefaultBoard, "/api/t1/kiosk/" + link.URL[strings.LastIndex(link.URL, "/k/")+3:] + "/session"
}

// TestKioskExchangeKeepsActiveDisplays: whoever holds a kiosk link cannot
// log the displays that use it out (the review's reproduction: 60
// exchanges from other addresses ended display 1). Exchanges of one link
// are limited, and a session in use is never ended to make room.
func TestKioskExchangeKeepsActiveDisplays(t *testing.T) {
	e := newAdminEnvWith(t, func(o *Options) { o.TrustedProxies = []string{"127.0.0.1"} })
	board, exchange := kioskLink(t, e)
	display := e.client()
	display.expect("POST", exchange, nil, xff("192.0.2.10"), 200)
	display.expect("GET", fmt.Sprintf("/api/t1/boards/%d", board), nil, nil, 200)
	ok, refused := 0, 0
	for i := range 60 {
		r := e.client().do("POST", exchange, nil, xff(fmt.Sprintf("2001:db8:%x::1", 0x200+i)))
		switch r.status {
		case 200:
			ok++
		case 429:
			refused++
		default:
			t.Fatalf("exchange %d: %d %s", i, r.status, r.body)
		}
	}
	if refused == 0 || ok >= auth.MaxKioskSessionsPerLink {
		t.Fatalf("%d exchanges succeeded and %d were refused", ok, refused)
	}
	display.expect("GET", fmt.Sprintf("/api/t1/boards/%d", board), nil, nil, 200)
	display.expect("GET", "/api/t1/session", nil, nil, 200)
	list, err := e.a.Store.Sessions().ListByBoard(t.Context(), board)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) > auth.MaxKioskSessionsPerLink {
		t.Fatalf("%d kiosk sessions of the link", len(list))
	}
}

// TestKioskDisplayReopensFullLink: a display that opens its link again
// (after a restart) from the same network gets a session even when the
// link is full and every session is in use: a session of the same client
// prefix may be ended. Another network still waits.
func TestKioskDisplayReopensFullLink(t *testing.T) {
	e := newAdminEnvWith(t, func(o *Options) { o.TrustedProxies = []string{"127.0.0.1"} })
	board, exchange := kioskLink(t, e)
	displays := make([]*client, auth.MaxKioskSessionsPerLink)
	for i := range displays {
		displays[i] = e.client()
		displays[i].expect("POST", exchange, nil, xff(fmt.Sprintf("2001:db8:%x::1", 0x300+i)), 200)
	}
	e.clock.Advance(2 * time.Hour) // the link's hourly exchanges are refilled
	for _, d := range displays {
		d.expect("GET", fmt.Sprintf("/api/t1/boards/%d", board), nil, nil, 200) // all in use
	}
	e.client().expect("POST", exchange, nil, xff("2001:db8:ffff::1"), 429)
	restarted := e.client()
	restarted.expect("POST", exchange, nil, xff("2001:db8:305::2"), 200) // the /64 of display 5
	restarted.expect("GET", "/api/t1/session", nil, nil, 200)
	displays[5].expect("GET", "/api/t1/session", nil, nil, 401)
	for i, d := range displays {
		if i != 5 {
			d.expect("GET", "/api/t1/session", nil, nil, 200)
		}
	}
}

// TestKioskExchangesLimitedPerClientPrefix: one client (one /64, rotating
// addresses) cannot exchange kiosk links without limit, even spread over
// several links.
func TestKioskExchangesLimitedPerClientPrefix(t *testing.T) {
	e := newAdminEnvWith(t, func(o *Options) { o.TrustedProxies = []string{"127.0.0.1"} })
	var paths []string
	for range 5 {
		_, p := kioskLink(t, e)
		paths = append(paths, p)
	}
	refused := -1
	for i := range 90 {
		r := e.client().do("POST", paths[i%len(paths)], nil, xff(fmt.Sprintf("2001:db8:9:9::%x", i+1)))
		if r.status == 429 {
			refused = i
			break
		}
		if r.status != 200 {
			t.Fatalf("exchange %d: %d %s", i, r.status, r.body)
		}
	}
	if refused < 0 {
		t.Fatal("90 exchanges from one /64 were never limited")
	}
	// Another client is not affected.
	e.client().expect("POST", paths[0], nil, xff("2001:db8:10:10::1"), 200)
}

// TestPendingSignupsExpire: with open sign-up, an account that was never
// activated is deleted once its last activation link has expired; a
// pending account with a live link and active accounts stay.
func TestPendingSignupsExpire(t *testing.T) {
	e := newAdminEnv(t)
	e.owner.expect("PATCH", "/api/t1/admin/settings", map[string]any{"auth.signup": "open", "smtp.host": "127.0.0.1",
		"smtp.from": "tomoshibi@example.invalid"}, nil, 200)
	ctx := t.Context()
	// The jobs as started: the wall clock runs with the uptime (the purge
	// waits after a clock jump).
	j, start := e.a.jobs, e.clock.Now()
	j.lastTick, j.lastUp = start, 0
	tick := func() { j.tick(ctx, e.clock.Now(), e.clock.Now().Sub(start)) }
	e.client().expect("POST", "/api/t1/signup", map[string]any{"email": "stale@example.invalid"}, nil, 202)
	e.client().expect("POST", "/api/t1/signup", map[string]any{"email": "late@example.invalid"}, nil, 202)
	e.clock.Advance(20 * time.Hour)
	// The owner of the second address asks again: a new link, valid 24 h.
	e.client().expect("POST", "/api/t1/signup", map[string]any{"email": "late@example.invalid"}, nil, 202)
	e.clock.Advance(5 * time.Hour) // 25 h after the first links
	tick()
	if _, err := e.a.Store.Users().ByEmail(ctx, "stale@example.invalid"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("pending account after its link expired: %v", err)
	}
	if u, err := e.a.Store.Users().ByEmail(ctx, "late@example.invalid"); err != nil || u.State != domain.UserPending {
		t.Fatalf("pending account with a live link: %+v, %v", u, err)
	}
	if _, err := e.a.Store.Users().ByEmail(ctx, "owner@example.invalid"); err != nil {
		t.Fatalf("active account: %v", err)
	}
	e.clock.Advance(20 * time.Hour)
	tick()
	if _, err := e.a.Store.Users().ByEmail(ctx, "late@example.invalid"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("pending account after its second link expired: %v", err)
	}
	// The address can sign up again.
	e.client().expect("POST", "/api/t1/signup", map[string]any{"email": "stale@example.invalid"}, nil, 202)
}

// TestInviteTakesOverPendingSignup: a stranger's sign-up for an invited
// address does not block the invitation; the invitee gets the invited
// role, and the stranger's activation link ends.
func TestInviteTakesOverPendingSignup(t *testing.T) {
	e := newAdminEnv(t)
	e.owner.expect("PATCH", "/api/t1/admin/settings", map[string]any{"auth.signup": "open", "smtp.host": "127.0.0.1",
		"smtp.from": "tomoshibi@example.invalid"}, nil, 200)
	e.client().expect("POST", "/api/t1/signup", map[string]any{"email": "invitee@example.invalid"}, nil, 202)
	activation := e.mail.token(t, "invitee@example.invalid", "/activate")
	var link struct{ URL string }
	e.owner.expect("POST", "/api/t1/admin/invites", map[string]any{"email": "invitee@example.invalid", "role": "viewer"}, nil, 201).json(t, &link)
	token := link.URL[strings.Index(link.URL, "?t=")+3:]
	invitee := e.client()
	var me struct{ Email, Role string }
	invitee.expect("POST", "/api/t1/invites/accept", map[string]any{"token": token, "password": "the invitee's password",
		"name": "Invitee"}, nil, 201).json(t, &me)
	if me.Email != "invitee@example.invalid" || me.Role != "viewer" {
		t.Fatalf("accepted %+v", me)
	}
	e.client().expect("POST", "/api/t1/signup/activate", map[string]any{"token": activation, "password": "the stranger's password"}, nil, 404)
	e.client().expect("POST", "/api/t1/session", map[string]any{"email": "invitee@example.invalid", "password": "the invitee's password"}, nil, 200)
	// An active account still blocks an invitation.
	e.owner.expect("POST", "/api/t1/admin/invites", map[string]any{"email": "invitee@example.invalid"}, nil, 409)
}

// TestResetRestoresLoginBehindProxy: behind a trusted proxy, the owner who
// redeems a reset link while the account-wide count of the account holds
// logs in with the new password from the same client at once (the review's
// reproduction: "too many attempts; retry after 2m25s"). The handler passes
// the client address of the request, not the proxy's.
func TestResetRestoresLoginBehindProxy(t *testing.T) {
	e := newAdminEnvWith(t, func(o *Options) { o.TrustedProxies = []string{"127.0.0.1"} })
	var link struct{ URL string }
	e.owner.expect("POST", fmt.Sprintf("/api/t1/admin/users/%d/reset-link", e.me.ID), nil, nil, 200).json(t, &link)
	token := link.URL[strings.Index(link.URL, "?t=")+3:]
	attacker := e.client()
	for i := range 130 {
		r := attacker.do("POST", "/api/t1/session", map[string]any{"email": "owner@example.invalid",
			"password": "guess " + fmt.Sprint(i)}, xff(fmt.Sprintf("2001:db8:%x::1", 0x100+i)))
		if r.status != 401 && r.status != 429 {
			t.Fatalf("guess %d: %d %s", i, r.status, r.body)
		}
	}
	home := xff("203.0.113.77")
	owner := e.client()
	owner.expect("POST", "/api/t1/session", map[string]any{"email": "owner@example.invalid",
		"password": "correct horse battery"}, home, 429)
	owner.expect("POST", "/api/t1/password/reset", map[string]any{"token": token, "password": "a new battery staple"}, home, 204)
	owner.expect("POST", "/api/t1/session", map[string]any{"email": "owner@example.invalid",
		"password": "a new battery staple"}, home, 200)
	e.client().expect("POST", "/api/t1/session", map[string]any{"email": "owner@example.invalid",
		"password": "a new battery staple"}, xff("2001:db8:ffff::1"), 200)
}

// --- end last-auth ---
