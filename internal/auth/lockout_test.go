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

// --- last-auth: the way back in while the account-wide count holds ---

// guessFrom sends n wrong logins of email, each from a /64 of its own
// (2001:db8:<next+i>::1), and returns the next unused /64 number.
func guessFrom(t *testing.T, f *fixture, email string, next, n int) int {
	t.Helper()
	for i := range n {
		_, err := f.svc.Login(t.Context(), email, "wrong", fmt.Sprintf("2001:db8:%x::1", next+i))
		loginOutcome(t, err)
	}
	return next + n
}

// pollFor has an attacker guess the password of email every 5 seconds for
// d, each time from a /64 of its own (2001:db8:<next+i>::1), as in the
// review's reproduction, and returns the next unused /64 number.
func pollFor(t *testing.T, f *fixture, email string, next int, d time.Duration) int {
	t.Helper()
	for end := f.clock.Now().Add(d); f.clock.Now().Before(end); next++ {
		_, err := f.svc.Login(t.Context(), email, "wrong", fmt.Sprintf("2001:db8:%x::1", next))
		loginOutcome(t, err)
		f.clock.Advance(5 * time.Second)
	}
	return next
}

// waitOf returns the wait of a throttled login and 0 for any other answer
// but an unexpected error.
func waitOf(t *testing.T, err error) time.Duration {
	t.Helper()
	var te *ThrottledError
	if errors.As(err, &te) {
		return te.RetryAfter
	}
	if err != nil && !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("login: %v", err)
	}
	return 0
}

// TestResetRestoresLogin: redeeming a reset link proves the mailbox. While
// the account-wide count holds, the owner who sets a new password with a
// reset link logs in from the network of the reset, and from a new network
// too (the count is forgotten), instead of "too many attempts; retry after
// 2m25s" (the review's reproduction). When the attack goes on and the
// count holds again, the network of the reset is still known.
func TestResetRestoresLogin(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	const owner, home = "owner@example.invalid", "203.0.113.77"
	u := f.user(t, owner, "correct horse", domain.RoleMember, domain.UserActive)
	next := guessFrom(t, f, owner, 0x100, 130)
	if _, err := f.svc.Login(ctx, owner, "correct horse", home); !loginOutcome(t, err) {
		t.Fatal("precondition: the account-wide count does not hold")
	}
	link, err := f.svc.ResetLink(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ResetPassword(ctx, link.Token, "a new battery staple", home); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if _, err := f.svc.Login(ctx, owner, "a new battery staple", "2001:db8:ffff::1"); err != nil {
		t.Fatalf("a new network right after the reset: %v", err)
	}
	guessFrom(t, f, owner, next, 130) // the attack goes on
	if _, err := f.svc.Login(ctx, owner, "a new battery staple", "2001:db8:fffe::1"); !loginOutcome(t, err) {
		t.Fatal("a new network logged in while the account-wide count holds again")
	}
	if _, err := f.svc.Login(ctx, owner, "a new battery staple", home); err != nil {
		t.Fatalf("owner from the network of the reset: %v", err)
	}
}

// TestActivationAndInvitationRestoreLogin: an activation and an accepted
// invitation prove the mailbox as well: the network they came from is
// known to the account and the account-wide count of the address, run up
// while the sign-up was pending, is forgotten.
func TestActivationAndInvitationRestoreLogin(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	is, err := f.svc.Signup(ctx, "new@example.invalid", "ja", "192.0.2.1")
	if err != nil || is.Token == "" {
		t.Fatalf("sign-up: %+v, %v", is, err)
	}
	next := guessFrom(t, f, "new@example.invalid", 0x100, 130)
	if _, err := f.svc.Activate(ctx, is.Token, "a new battery staple", "203.0.113.80"); err != nil {
		t.Fatalf("activation: %v", err)
	}
	for _, src := range []string{"203.0.113.80", "2001:db8:ffff::1"} {
		if _, err := f.svc.Login(ctx, "new@example.invalid", "a new battery staple", src); err != nil {
			t.Fatalf("after the activation, from %s: %v", src, err)
		}
	}

	// An invitation that takes over a pending sign-up whose address is
	// under attack.
	if _, err := f.svc.Signup(ctx, "guest@example.invalid", "ja", "192.0.2.2"); err != nil {
		t.Fatal(err)
	}
	guessFrom(t, f, "guest@example.invalid", next, 130)
	inv, err := f.svc.CreateInvite(ctx, "guest@example.invalid", domain.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AcceptInvite(ctx, inv.Token, "a new battery staple", "Guest", "ja", "203.0.113.81"); err != nil {
		t.Fatalf("invitation: %v", err)
	}
	for _, src := range []string{"203.0.113.81", "2001:db8:fffe::1"} {
		if _, err := f.svc.Login(ctx, "guest@example.invalid", "a new battery staple", src); err != nil {
			t.Fatalf("after the invitation, from %s: %v", src, err)
		}
	}
}

// TestAccountWideWaitIsShort: the account-wide wait of a client the account
// does not know is at most a minute (the wait of one client still grows to
// 15 minutes). An attacker who polls from new networks re-arms it with the
// first guess after every wait, and held the owner of a new network out for
// 15 minutes at a time (the review's reproduction: 0 of 720 logins in 12
// hours). Guesses at an address without an account wait alike (S-05).
func TestAccountWideWaitIsShort(t *testing.T) {
	f := newFixture(t)
	f.user(t, "owner@example.invalid", "correct horse", domain.RoleMember, domain.UserActive)
	// worst returns the longest wait of a client that tries email once a
	// minute for an hour, from net(i), while the attacker polls.
	worst := func(email, password string, net func(i int) string, next int) time.Duration {
		next = guessFrom(t, f, email, next, 100)
		next = pollFor(t, f, email, next, 2*time.Hour)
		var w time.Duration
		for i := range 60 {
			_, err := f.svc.Login(t.Context(), email, password, net(i))
			w = max(w, waitOf(t, err))
			next = pollFor(t, f, email, next, time.Minute)
		}
		f.clock.Advance(24 * time.Hour) // the next run starts afresh
		return w
	}
	home := func(int) string { return "203.0.113.77" }
	if w := worst("owner@example.invalid", "correct horse", home, 0x10000); w > time.Minute {
		t.Errorf("the owner from a new network waits up to %v, want at most a minute", w)
	}
	fresh := func(i int) string { return fmt.Sprintf("2001:db8:fffe:%x::1", i) }
	account := worst("owner@example.invalid", "wrong", fresh, 0x20000)
	nobody := worst("nobody@example.invalid", "wrong", fresh, 0x30000)
	if account <= 0 || account > time.Minute || account != nobody {
		t.Errorf("guesses from new networks wait up to %v at an account and up to %v at an address without one, want the same, at most a minute",
			account, nobody)
	}
}

// TestAccountFailuresFade: the account-wide count is forgotten over time even
// while guesses go on. One guess every 40 minutes after an hour of polling
// used to keep the count, and the wait of every new network, for ever (a
// count was only forgotten an hour after its last failure).
func TestAccountFailuresFade(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	const owner = "owner@example.invalid"
	f.user(t, owner, "correct horse", domain.RoleMember, domain.UserActive)
	next := guessFrom(t, f, owner, 0x100, 100)
	next = pollFor(t, f, owner, next, time.Hour)
	for round := range 3 {
		f.clock.Advance(40 * time.Minute)
		next = guessFrom(t, f, owner, next, 1)
		f.clock.Advance(30 * time.Second)
		_, err := f.svc.Login(ctx, owner, "correct horse", "2001:db8:ffff::1")
		if err == nil {
			t.Logf("a new network logged in in round %d", round+1)
			return
		}
		loginOutcome(t, err)
	}
	t.Fatal("a new network still waits after 2 hours of one guess every 40 minutes")
}

// TestResetRequestsOfAttackedAddress: someone who asks for reset links of an
// address over and over, from a new network each time, no longer keeps its
// owner from asking (the review's reproduction: 0 of 360 requests of the
// owner accepted in 6 hours). The address still gets at most one mail per
// wait (none for the first five, then 1 s, 2 s ... up to 15 minutes), and a
// fresh link reaches the mailbox at least every 15 minutes, whoever asked.
func TestResetRequestsOfAttackedAddress(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	const owner, home = "owner@example.invalid", "203.0.113.77"
	f.user(t, owner, "correct horse", domain.RoleMember, domain.UserActive)
	start := f.clock.Now()
	var mailed []time.Time
	var last string
	ask := func(source string) error {
		is, _, err := f.svc.RequestReset(ctx, owner, source)
		var te *ThrottledError
		if err != nil && !errors.As(err, &te) {
			t.Fatalf("reset request from %s: %v", source, err)
		}
		if is.Token != "" {
			mailed = append(mailed, f.clock.Now())
			last = is.Token
		}
		return err
	}
	refused := 0
	for i := 0; f.clock.Now().Sub(start) < 6*time.Hour; i++ {
		_ = ask(fmt.Sprintf("2001:db8:%x::1", 0x1000+i)) // the attacker, every 10 s
		if i%180 == 90 {                                 // the owner, every 30 minutes
			if ask(home) != nil {
				refused++
			}
		}
		f.clock.Advance(10 * time.Second)
	}
	if refused > 0 {
		t.Fatalf("%d of 12 requests of the owner refused", refused)
	}
	if max := 15 + int(6*time.Hour/(15*time.Minute)); len(mailed) > max {
		t.Errorf("%d mails in 6 hours, want at most %d", len(mailed), max)
	}
	gaps := append([]time.Time{start}, mailed...)
	for i := 1; i < len(gaps); i++ {
		if d := gaps[i].Sub(gaps[i-1]); d > 15*time.Minute+10*time.Second {
			t.Fatalf("no mail between %v and %v", gaps[i-1].Sub(start), gaps[i].Sub(start))
		}
	}
	if d := f.clock.Now().Sub(mailed[len(mailed)-1]); d > 15*time.Minute+10*time.Second {
		t.Fatalf("no mail in the last %v", d)
	}
	if _, err := f.svc.ResetPassword(ctx, last, "a new battery staple", home); err != nil {
		t.Fatalf("the newest link: %v", err)
	}
}

// --- end last-auth ---
