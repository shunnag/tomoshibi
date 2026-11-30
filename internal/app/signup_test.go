// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"testing"
	"time"
)

// TestSignupRequesterGainsNothing: open sign-up keeps no password from the
// unauthenticated request. Whoever opens the mailed link chooses the
// password at activation, so a person who asked for a sign-up with
// someone else's address cannot log in to the activated account; the
// owner of the address can still sign up while the account is pending.
func TestSignupRequesterGainsNothing(t *testing.T) {
	e := newAdminEnv(t)
	e.owner.expect("PATCH", "/api/t1/admin/settings", map[string]any{"auth.signup": "open", "smtp.host": "127.0.0.1",
		"smtp.from": "tomoshibi@example.invalid"}, nil, 200)
	attacker := e.client()
	attacker.expect("POST", "/api/t1/signup", map[string]any{"email": "victim@example.invalid", "password": "Attacker-Knows-1"}, nil, 202)
	attacker.expect("POST", "/api/t1/session", map[string]any{"email": "victim@example.invalid", "password": "Attacker-Knows-1"}, nil, 401)
	first := e.mail.token(t, "victim@example.invalid", "/activate")

	// The owner of the address asks again: a new link for the pending
	// account, no password needed.
	e.clock.Advance(time.Minute)
	victim := e.client()
	before := e.mail.count()
	victim.expect("POST", "/api/t1/signup", map[string]any{"email": "victim@example.invalid"}, nil, 202)
	for deadline := time.Now().Add(5 * time.Second); e.mail.count() == before && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond) // the mail is sent after the answer
	}
	second := e.mail.token(t, "victim@example.invalid", "/activate")
	if second == first {
		t.Fatal("no new activation link for the pending account")
	}
	victim.expect("POST", "/api/t1/signup/activate", map[string]any{"token": second}, invalid, 400) // the password is required
	victim.expect("POST", "/api/t1/signup/activate", map[string]any{"token": second, "password": "password"}, nil, 400)
	var me struct{ Email, Role string }
	victim.expect("POST", "/api/t1/signup/activate", map[string]any{"token": second, "password": "the victim's own password"}, nil, 200).json(t, &me)
	if me.Email != "victim@example.invalid" || me.Role != "member" {
		t.Fatalf("activated %+v", me)
	}
	victim.expect("GET", "/api/t1/me", nil, nil, 200)
	// The other link of the account ended with the activation.
	attacker.expect("POST", "/api/t1/signup/activate", map[string]any{"token": first, "password": "Attacker-Knows-2"}, nil, 404)
	attacker.expect("POST", "/api/t1/session", map[string]any{"email": "victim@example.invalid", "password": "Attacker-Knows-1"}, nil, 401)
	e.client().expect("POST", "/api/t1/session", map[string]any{"email": "victim@example.invalid", "password": "the victim's own password"}, nil, 200)
}
