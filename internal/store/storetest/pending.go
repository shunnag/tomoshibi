// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package storetest

import (
	"errors"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// --- last-auth ---

// testReapPendingUsers: only pending accounts created before the cutoff
// that never logged in, hold no live token and own nothing are removed,
// with their tokens.
func testReapPendingUsers(t *testing.T, open Opener) {
	s := open(t)
	old, cutoff := now.Add(-48*time.Hour), now.Add(-24*time.Hour)
	mk := func(email string, state domain.UserState, created time.Time) domain.User {
		t.Helper()
		u, err := s.Users().Create(ctx(t), store.UserCreate{Email: email, Role: domain.RoleMember, State: state, Now: created})
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	token := func(u domain.User, b byte, kind domain.TokenKind, exp time.Time) {
		t.Helper()
		if err := s.Users().CreateToken(ctx(t), domain.UserToken{TokenHash: []byte{0x5e, b}, Kind: kind, UserID: u.ID, Expires: exp}); err != nil {
			t.Fatal(err)
		}
	}
	stale := mk("stale@example.invalid", domain.UserPending, old)
	token(stale, 1, domain.TokenActivation, now.Add(-time.Hour)) // expired
	bare := mk("bare@example.invalid", domain.UserPending, old)
	live := mk("live@example.invalid", domain.UserPending, old)
	token(live, 2, domain.TokenActivation, now.Add(-time.Hour))
	token(live, 3, domain.TokenActivation, now.Add(time.Hour)) // a newer link
	reset := mk("reset@example.invalid", domain.UserPending, old)
	token(reset, 4, domain.TokenReset, now.Add(time.Hour))
	fresh := mk("fresh@example.invalid", domain.UserPending, now.Add(-time.Hour))
	owning := mk("owning@example.invalid", domain.UserPending, old)
	if _, _, err := s.Channels().Create(ctx(t), newChannel(0, owning.ID)); err != nil {
		t.Fatal(err)
	}
	active := mk("active@example.invalid", domain.UserActive, old)
	n, err := s.Maintenance().ReapPendingUsers(ctx(t), cutoff, now)
	if err != nil || n != 2 {
		t.Fatalf("ReapPendingUsers = %d, %v; want 2", n, err)
	}
	for _, u := range []domain.User{stale, bare} {
		if _, err := s.Users().Get(ctx(t), u.ID); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s: %v, want removed", u.Email, err)
		}
	}
	for _, u := range []domain.User{live, reset, fresh, owning, active} {
		if _, err := s.Users().Get(ctx(t), u.ID); err != nil {
			t.Errorf("%s: %v, want kept", u.Email, err)
		}
	}
	if _, err := s.Users().PeekToken(ctx(t), []byte{0x5e, 3}, domain.TokenActivation, now); err != nil {
		t.Errorf("live link of a kept account: %v", err)
	}
	if n, err := s.Maintenance().ReapPendingUsers(ctx(t), cutoff, now); err != nil || n != 0 {
		t.Fatalf("second run = %d, %v", n, err)
	}
}

// --- end last-auth ---
