// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"fmt"
	"testing"

	"github.com/shunnag/tomoshibi/internal/domain"
)

// TestWebThrottlesKeyOnForwardedClient: behind a trusted reverse proxy the
// web throttles (login source, reset mail) and the session list use the
// client that X-Forwarded-For names, not the proxy's address, so the
// failures of one client do not lock every other client out.
func TestWebThrottlesKeyOnForwardedClient(t *testing.T) {
	e := newAdminEnvWith(t, func(o *Options) { o.TrustedProxies = []string{"127.0.0.1"} })
	e.user("member@example.invalid", domain.RoleMember)
	attacker := e.client()
	fromA := map[string]string{"X-Forwarded-For": "198.51.100.7"}
	victim := e.client()
	fromB := map[string]string{"X-Forwarded-For": "203.0.113.9"}

	// Distinct unknown accounts: only the per-source bucket fills.
	throttled := false
	for i := range 30 {
		r := attacker.do("POST", "/api/t1/session", map[string]any{"email": fmt.Sprintf("n%d@example.invalid", i), "password": "wrong password"}, fromA)
		switch r.status {
		case 401:
		case 429:
			throttled = true
		default:
			t.Fatalf("attempt %d: %d %s", i, r.status, r.body)
		}
	}
	if !throttled {
		t.Fatal("the attacking client was never throttled")
	}
	victim.expect("POST", "/api/t1/session", map[string]any{"email": "member@example.invalid", "password": "member password"}, fromB, 200)

	// The session list shows the forwarded client.
	var sessions []struct {
		IP      string
		Current bool
	}
	victim.expect("GET", "/api/t1/me/sessions", nil, nil, 200).json(t, &sessions)
	found := false
	for _, s := range sessions {
		if s.Current {
			found = true
			if s.IP != "203.0.113.9" {
				t.Errorf("session address %q, want the forwarded client 203.0.113.9", s.IP)
			}
		}
	}
	if !found {
		t.Fatalf("no current session in %+v", sessions)
	}

	// Reset mail: the attacker's requests do not use up another client's bucket.
	for i := range 8 {
		r := attacker.do("POST", "/api/t1/password/forgot", map[string]any{"email": fmt.Sprintf("m%d@example.invalid", i)}, fromA)
		if r.status != 202 && r.status != 429 {
			t.Fatalf("forgot %d: %d %s", i, r.status, r.body)
		}
	}
	attacker.expect("POST", "/api/t1/password/forgot", map[string]any{"email": "m99@example.invalid"}, fromA, 429)
	victim.expect("POST", "/api/t1/password/forgot", map[string]any{"email": "member@example.invalid"}, fromB, 202)
}
