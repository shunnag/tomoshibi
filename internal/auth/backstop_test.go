// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package auth

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
)

// --- last-auth: client prefixes and the account-wide backstop ---

// loginOutcome sorts a failed login into wrong (ErrInvalidCredentials) and
// throttled (*ThrottledError); anything else fails the test.
func loginOutcome(t *testing.T, err error) (throttled bool) {
	t.Helper()
	var te *ThrottledError
	switch {
	case errors.As(err, &te):
		return true
	case errors.Is(err, ErrInvalidCredentials):
		return false
	}
	t.Fatalf("login: %v", err)
	return false
}

// TestLoginThrottleKeysOnIPv6Prefix: the per-source and per-(account,
// source) throttles count a whole IPv6 /64, so a client cannot escape them
// by taking a new address of its /64 for every guess. Another /64 is not
// delayed by those failures.
func TestLoginThrottleKeysOnIPv6Prefix(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	f.user(t, "owner@example.invalid", "correct horse", domain.RoleMember, domain.UserActive)
	throttled := 0
	for i := range 30 {
		_, err := f.svc.Login(ctx, "owner@example.invalid", "wrong", fmt.Sprintf("2001:db8:1:2::%x", i+1))
		if loginOutcome(t, err) {
			throttled++
		}
	}
	if throttled == 0 {
		t.Fatal("30 guesses from 30 addresses of one /64 were never throttled")
	}
	// Distinct accounts from rotating addresses of one /64: the source
	// throttle (20 free failures) holds as well.
	throttled = 0
	for i := range 30 {
		_, err := f.svc.Login(ctx, fmt.Sprintf("n%d@example.invalid", i), "wrong", fmt.Sprintf("2001:db8:1:2:ffff::%x", i+1))
		if loginOutcome(t, err) {
			throttled++
		}
	}
	if throttled == 0 {
		t.Fatal("30 logins of distinct accounts from one /64 were never throttled")
	}
	if _, err := f.svc.Login(ctx, "owner@example.invalid", "correct horse", "2001:db8:1:3::1"); err != nil {
		t.Fatalf("another /64: %v", err)
	}
	// IPv4 keeps the full address: a neighbour is not delayed.
	for range 25 {
		_, _ = f.svc.Login(ctx, "owner@example.invalid", "wrong", "198.51.100.7")
	}
	if _, err := f.svc.Login(ctx, "owner@example.invalid", "correct horse", "198.51.100.8"); err != nil {
		t.Fatalf("neighbouring IPv4 address: %v", err)
	}
}

// TestLoginAccountBackstop: an attacker who takes a new /64 (or a new IPv4
// address) for every guess is stopped by the account-wide count: after
// about 100 failures, clients that have not logged in to the account
// before wait, even with the right password. The owner, from a network
// it logged in from before, still logs in at once.
func TestLoginAccountBackstop(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner := f.user(t, "owner@example.invalid", "correct horse", domain.RoleAdmin, domain.UserActive)
	if _, err := f.svc.Login(ctx, "owner@example.invalid", "correct horse", "2001:db8:aaaa:1::10"); err != nil {
		t.Fatal(err)
	}
	// A browser session from an IPv4 address (the prefixes of live
	// sessions are known as well).
	if _, _, err := f.svc.StartSession(ctx, owner.ID, "203.0.113.5", "test"); err != nil {
		t.Fatal(err)
	}
	refusedAt := -1
	for i := range 150 {
		src := fmt.Sprintf("2001:db8:%x::1", 0x100+i)
		if i%2 == 1 {
			src = fmt.Sprintf("198.51.100.%d", i)
		}
		_, err := f.svc.Login(ctx, "owner@example.invalid", "wrong", src)
		if loginOutcome(t, err) && refusedAt < 0 {
			refusedAt = i
		}
	}
	if refusedAt < 0 {
		t.Fatal("150 guesses from 150 networks were never throttled")
	}
	if refusedAt < 90 || refusedAt > 110 {
		t.Errorf("account-wide throttle from guess %d, want about 100", refusedAt+1)
	}
	if _, err := f.svc.Login(ctx, "owner@example.invalid", "correct horse", "2001:db8:ffff::1"); !loginOutcome(t, err) {
		t.Fatal("a new network logged in while the account-wide throttle holds")
	}
	// The owner's networks are not delayed: the /64 of an earlier login and
	// the address of a live session.
	if _, err := f.svc.Login(ctx, "owner@example.invalid", "correct horse", "2001:db8:aaaa:1::77"); err != nil {
		t.Fatalf("owner from the /64 of an earlier login: %v", err)
	}
	if _, err := f.svc.Login(ctx, "owner@example.invalid", "correct horse", "203.0.113.5"); err != nil {
		t.Fatalf("owner from the address of a live session: %v", err)
	}
	// A wrong password from a known network is still only a failure.
	if _, err := f.svc.Login(ctx, "owner@example.invalid", "wrong", "203.0.113.5"); loginOutcome(t, err) {
		t.Fatal("a known network was throttled by other clients' failures")
	}
	// The delay ends: an hour after the last failure the count is forgotten.
	f.clock.Advance(61 * time.Minute)
	if _, err := f.svc.Login(ctx, "owner@example.invalid", "correct horse", "2001:db8:ffff::1"); err != nil {
		t.Fatalf("a new network an hour after the attack: %v", err)
	}
}

// TestLoginBackstopUnknownAddress: an address without an account is
// answered like an existing one (S-05): after about 100 failures from
// many networks, further attempts wait.
func TestLoginBackstopUnknownAddress(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	refusedAt := -1
	for i := range 130 {
		_, err := f.svc.Login(ctx, "nobody@example.invalid", "wrong", fmt.Sprintf("2001:db8:%x::1", 0x100+i))
		if loginOutcome(t, err) && refusedAt < 0 {
			refusedAt = i
		}
	}
	if refusedAt < 90 || refusedAt > 110 {
		t.Fatalf("unknown address: throttled from guess %d, want about 100", refusedAt+1)
	}
}

// TestLoginBackstopKnowsLiveSessionsAfterRestart: the networks of the
// account's live sessions are known to a freshly started service too.
func TestLoginBackstopKnowsLiveSessionsAfterRestart(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner := f.user(t, "owner@example.invalid", "correct horse", domain.RoleMember, domain.UserActive)
	if _, _, err := f.svc.StartSession(ctx, owner.ID, "2001:db8:aaaa:1::10", "test"); err != nil {
		t.Fatal(err)
	}
	svc := New(f.db, f.set, f.clock, Options{Params: cheap}) // a restart: nothing remembered in memory
	for i := range 120 {
		_, err := svc.Login(ctx, "owner@example.invalid", "wrong", fmt.Sprintf("2001:db8:%x::1", 0x100+i))
		loginOutcome(t, err)
	}
	if _, err := svc.Login(ctx, "owner@example.invalid", "correct horse", "2001:db8:ffff::1"); !loginOutcome(t, err) {
		t.Fatal("a new network logged in while the account-wide throttle holds")
	}
	if _, err := svc.Login(ctx, "owner@example.invalid", "correct horse", "2001:db8:aaaa:1::99"); err != nil {
		t.Fatalf("owner from the /64 of a live session: %v", err)
	}
}

// TestSetupThrottleKeysOnIPv6Prefix: wrong setup codes from rotating
// addresses of one /64 are throttled.
func TestSetupThrottleKeysOnIPv6Prefix(t *testing.T) {
	f := newFixture(t)
	if !f.svc.ArmSetup(NewSetupCode()) {
		t.Fatal("setup code not armed")
	}
	in := SetupInput{Code: "0000-0000-0000-0000-0000", Email: "owner@example.invalid", Password: "a long enough password"}
	throttled := false
	for i := range 12 {
		_, err := f.svc.CompleteSetup(t.Context(), in, fmt.Sprintf("2001:db8:5:6::%x", i+1))
		var te *ThrottledError
		if errors.As(err, &te) {
			throttled = true
			break
		}
		if !errors.Is(err, ErrBadSetupCode) {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
	}
	if !throttled {
		t.Fatal("wrong setup codes from one /64 were never throttled")
	}
}

// TestMailThrottleKeysOnIPv6Prefix: sign-up and reset mails are counted
// per /64, so rotating addresses do not send unlimited mail.
func TestMailThrottleKeysOnIPv6Prefix(t *testing.T) {
	f := newFixture(t)
	throttled := false
	for i := range 12 {
		_, err := f.svc.Signup(t.Context(), fmt.Sprintf("s%d@example.invalid", i), "ja", fmt.Sprintf("2001:db8:7:8::%x", i+1))
		var te *ThrottledError
		if errors.As(err, &te) {
			throttled = true
			break
		}
		if err != nil {
			t.Fatalf("sign-up %d: %v", i+1, err)
		}
	}
	if !throttled {
		t.Fatal("sign-ups from one /64 were never throttled")
	}
	throttled = false
	for i := range 12 {
		_, _, err := f.svc.RequestReset(t.Context(), fmt.Sprintf("r%d@example.invalid", i), fmt.Sprintf("2001:db8:7:9::%x", i+1))
		var te *ThrottledError
		if errors.As(err, &te) {
			throttled = true
			break
		}
		if err != nil {
			t.Fatalf("reset %d: %v", i+1, err)
		}
	}
	if !throttled {
		t.Fatal("reset requests from one /64 were never throttled")
	}
}

// TestLoginBackstopSurvivesJunkFlood: failures of made-up addresses do
// not push an existing account's count out of its table.
func TestLoginBackstopSurvivesJunkFlood(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	f.user(t, "owner@example.invalid", "correct horse", domain.RoleMember, domain.UserActive)
	f.svc.failedNames.limit = 10
	for i := range 110 {
		_, err := f.svc.Login(ctx, "owner@example.invalid", "wrong", fmt.Sprintf("2001:db8:%x::1", 0x100+i))
		loginOutcome(t, err)
	}
	for i := range 50 {
		_, err := f.svc.Login(ctx, fmt.Sprintf("junk%d@example.invalid", i), "wrong", fmt.Sprintf("2001:db8:%x::1", 0x1000+i))
		loginOutcome(t, err)
	}
	if _, err := f.svc.Login(ctx, "owner@example.invalid", "correct horse", "2001:db8:ffff::1"); !loginOutcome(t, err) {
		t.Fatal("the account's count was pushed out by made-up addresses")
	}
}

func TestSourcePrefix(t *testing.T) {
	for in, want := range map[string]string{
		"2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64",
		"2001:db8:1:2::1%eth0": "2001:db8:1:2::/64",
		"192.0.2.7":            "192.0.2.7",
		"::ffff:192.0.2.7":     "192.0.2.7",
		"pipe":                 "pipe",
	} {
		if got := sourcePrefix(in); got != want {
			t.Errorf("sourcePrefix(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRateRefills(t *testing.T) {
	c := newTestClock()
	r := newRate(c, 3, time.Hour)
	for range 3 {
		if w := r.Wait("k"); w != 0 {
			t.Fatalf("within the rate: wait %v", w)
		}
		r.Take("k")
	}
	if w := r.Wait("k"); w != 20*time.Minute {
		t.Fatalf("beyond the rate: wait %v, want 20m", w)
	}
	if r.Wait("other") != 0 {
		t.Fatal("keys are not independent")
	}
	c.Advance(20 * time.Minute)
	if w := r.Wait("k"); w != 0 {
		t.Fatalf("after a refill: wait %v", w)
	}
}

// --- end last-auth ---
