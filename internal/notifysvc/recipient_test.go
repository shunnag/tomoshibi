// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package notifysvc_test

import (
	"errors"
	"testing"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/notifysvc"
	"github.com/shunnag/tomoshibi/internal/store"
)

// TestEmailTargetOwnAddressOnly: a member's e-mail target can only mail the
// member's own account address, so the instance's SMTP sender cannot be
// made to mail third parties; administrators may add other addresses,
// also to a member's target.
func TestEmailTargetOwnAddressOnly(t *testing.T) {
	f := newFixture(t, key, nil)
	ctx := t.Context()
	if _, err := f.svc.Create(ctx, f.owner, notifysvc.Input{Service: str("email"), Param: str("third-party@example.invalid")}); err == nil {
		t.Fatal("a member's e-mail target to a third party was accepted")
	} else if !hasField(err, "param") {
		t.Fatalf("refusal names no param: %v", err)
	}
	own := f.create(notifysvc.Input{Service: str("email"), Param: str("O@example.invalid")}) // case does not matter
	if _, err := f.svc.Update(ctx, f.owner, own.Target.ID, notifysvc.Input{Param: str("third-party@example.invalid")}); err == nil {
		t.Fatal("a member changed the address to a third party")
	}
	if len(f.mail.sent) != 0 {
		t.Fatalf("mail sent: %+v", f.mail.sent)
	}
	u, err := f.st.Users().Create(ctx, store.UserCreate{Email: "admin@example.invalid", Role: domain.RoleAdmin, State: domain.UserActive, Now: t0})
	if err != nil {
		t.Fatal(err)
	}
	admin := domain.Actor{UserID: u.ID, Role: domain.RoleAdmin, Session: domain.SessionFull}
	if _, err := f.svc.Create(ctx, admin, notifysvc.Input{Service: str("email"), Param: str("on-call@example.invalid")}); err != nil {
		t.Fatalf("administrator's target to another address: %v", err)
	}
	if _, err := f.svc.Update(ctx, admin, own.Target.ID, notifysvc.Input{Param: str("team@example.invalid")}); err != nil {
		t.Fatalf("administrator setting another address on a member's target: %v", err)
	}
}

func hasField(err error, field string) bool {
	var inv *domain.InvalidError
	if !errors.As(err, &inv) {
		return false
	}
	for _, f := range inv.Fields {
		if f.Field == field {
			return true
		}
	}
	return false
}
