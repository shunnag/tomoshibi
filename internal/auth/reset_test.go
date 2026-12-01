// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package auth

import (
	"errors"
	"testing"

	"github.com/shunnag/tomoshibi/internal/domain"
)

// TestResetInvalidatesOtherLinks: a password reset with one link, and a
// password change, end every other reset link of the user (an old mail or
// an old administrator hand-over must not take the account over later).
func TestResetInvalidatesOtherLinks(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	u := f.user(t, "owner@example.invalid", "correct horse", domain.RoleMember, domain.UserActive)
	first, err := f.svc.ResetLink(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.svc.ResetLink(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ResetPassword(ctx, first.Token, "a new battery staple", "192.0.2.1"); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if _, err := f.svc.ResetPassword(ctx, second.Token, "an attacker password", "192.0.2.1"); !errors.Is(err, ErrLinkInvalid) {
		t.Fatalf("second link after a reset: %v, want ErrLinkInvalid", err)
	}

	third, err := f.svc.ResetLink(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	u, err = f.db.Users().Get(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.ChangePassword(ctx, u, "a new battery staple", "yet another staple", nil); err != nil {
		t.Fatalf("change: %v", err)
	}
	if _, err := f.svc.ResetPassword(ctx, third.Token, "an attacker password", "192.0.2.1"); !errors.Is(err, ErrLinkInvalid) {
		t.Fatalf("reset link after a password change: %v, want ErrLinkInvalid", err)
	}
}
