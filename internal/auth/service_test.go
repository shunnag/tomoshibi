// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

type staticSettings struct{ s config.Snapshot }

func (s *staticSettings) Settings() config.Snapshot { return s.s }

type fixture struct {
	svc   *Service
	db    *sqlite.DB
	clock *testClock
	set   *staticSettings
	done  int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db, err := sqlite.Open(t.Context(), sqlite.Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	f := &fixture{db: db, clock: newTestClock(), set: &staticSettings{config.Defaults()}}
	f.svc = New(db, f.set, f.clock, Options{Params: cheap, SetupDone: func() { f.done++ }})
	return f
}

func (f *fixture) user(t *testing.T, email, password string, role domain.Role, state domain.UserState) domain.User {
	t.Helper()
	u, err := f.db.Users().Create(t.Context(), store.UserCreate{Email: email, PasswordHash: HashPassword(password, cheap),
		Role: role, State: state, Now: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestLogin(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	u := f.user(t, "owner@example.invalid", "correct horse", domain.RoleMember, domain.UserActive)
	f.user(t, "pending@example.invalid", "correct horse", domain.RoleMember, domain.UserPending)

	got, err := f.svc.Login(ctx, " OWNER@example.invalid ", "correct horse", "192.0.2.1")
	if err != nil || got.ID != u.ID || got.LastLogin == nil {
		t.Fatalf("login = %+v, %v", got, err)
	}
	for _, tc := range []struct{ email, pw string }{
		{"owner@example.invalid", "wrong horse"},
		{"nobody@example.invalid", "correct horse"},
		{"pending@example.invalid", "correct horse"},
	} {
		if _, err := f.svc.Login(ctx, tc.email, tc.pw, "192.0.2.1"); !errors.Is(err, ErrInvalidCredentials) {
			t.Errorf("%s: %v, want ErrInvalidCredentials", tc.email, err)
		}
	}
}

func TestLoginThrottle(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	f.user(t, "owner@example.invalid", "correct horse", domain.RoleMember, domain.UserActive)
	for i := 0; i < 5; i++ {
		if _, err := f.svc.Login(ctx, "owner@example.invalid", "wrong", "192.0.2.1"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
	}
	_, err := f.svc.Login(ctx, "owner@example.invalid", "wrong", "192.0.2.1")
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("6th attempt: %v", err)
	}
	var te *ThrottledError
	if _, err := f.svc.Login(ctx, "owner@example.invalid", "correct horse", "192.0.2.1"); !errors.As(err, &te) || te.RetryAfter != time.Second {
		t.Fatalf("throttled login = %v", err)
	}
	f.clock.Advance(time.Second)
	if _, err := f.svc.Login(ctx, "owner@example.invalid", "correct horse", "192.0.2.1"); err != nil {
		t.Fatalf("login after the delay: %v", err)
	}
	// Success resets the account for that client but not the source.
	if _, err := f.svc.Login(ctx, "owner@example.invalid", "wrong", "192.0.2.1"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("after reset: %v", err)
	}
}

// TestLoginThrottlePerClient: failures for an account are counted per
// client address, so a third party who knows the address cannot delay the
// owner's correct password from another client (the per-source limit
// still holds for the third party).
func TestLoginThrottlePerClient(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	f.user(t, "owner@example.invalid", "correct horse", domain.RoleAdmin, domain.UserActive)
	for i := 0; i < 12; i++ {
		_, err := f.svc.Login(ctx, "owner@example.invalid", "wrong", "198.51.100.7")
		var te *ThrottledError
		if !errors.Is(err, ErrInvalidCredentials) && !errors.As(err, &te) {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
		f.clock.Advance(10 * time.Millisecond)
	}
	var te *ThrottledError
	if _, err := f.svc.Login(ctx, "owner@example.invalid", "correct horse", "198.51.100.7"); !errors.As(err, &te) {
		t.Fatalf("the failing client is not throttled: %v", err)
	}
	if _, err := f.svc.Login(ctx, "owner@example.invalid", "correct horse", "203.0.113.9"); err != nil {
		t.Fatalf("the owner from another client was delayed: %v", err)
	}
	// A wrong password of the owner's client counts for that client only.
	if _, err := f.svc.Login(ctx, "owner@example.invalid", "wrong", "203.0.113.9"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("owner's own failure: %v", err)
	}
}

func TestSessionsLifecycle(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	s, err := f.set.s.With(config.KeyAuthSessionIdleH, int64(2))
	if err != nil {
		t.Fatal(err)
	}
	if s, err = s.With(config.KeyAuthSessionMaxH, int64(5)); err != nil {
		t.Fatal(err)
	}
	f.set.s = s
	u := f.user(t, "owner@example.invalid", "correct horse", domain.RoleMember, domain.UserActive)
	token, sess, err := f.svc.StartSession(ctx, u.ID, "192.0.2.1", "test agent")
	if err != nil || len(token) != sessionTokenLen || sess.Expires.Sub(sess.Created) != 2*time.Hour {
		t.Fatalf("start = %q %+v %v", token, sess, err)
	}
	if _, got, err := f.svc.Resolve(ctx, token); err != nil || got.ID != u.ID {
		t.Fatalf("resolve = %+v %v", got, err)
	}
	// Activity slides the idle expiry up to the absolute limit.
	for i := 0; i < 3; i++ {
		f.clock.Advance(90 * time.Minute)
		if _, _, err := f.svc.Resolve(ctx, token); err != nil {
			t.Fatalf("resolve after %d x 90 min: %v", i+1, err)
		}
	}
	f.clock.Advance(31 * time.Minute) // 5 h 1 min > 5 h absolute
	if _, _, err := f.svc.Resolve(ctx, token); !errors.Is(err, ErrNoSession) {
		t.Fatalf("absolute expiry: %v", err)
	}
	// Idle expiry.
	token, _, _ = f.svc.StartSession(ctx, u.ID, "", "")
	f.clock.Advance(2 * time.Hour)
	if _, _, err := f.svc.Resolve(ctx, token); !errors.Is(err, ErrNoSession) {
		t.Fatalf("idle expiry: %v", err)
	}
	// Logout and a disabled account end sessions.
	token, _, _ = f.svc.StartSession(ctx, u.ID, "", "")
	if err := f.svc.EndSession(ctx, token); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.Resolve(ctx, token); !errors.Is(err, ErrNoSession) {
		t.Fatalf("after logout: %v", err)
	}
	token, _, _ = f.svc.StartSession(ctx, u.ID, "", "")
	disabled := domain.UserDisabled
	if _, err := f.db.Users().Update(ctx, u.ID, store.UserPatch{State: &disabled}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.Resolve(ctx, token); !errors.Is(err, ErrNoSession) {
		t.Fatalf("disabled user: %v", err)
	}
	for _, bad := range []string{"", "short", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"} {
		if _, _, err := f.svc.Resolve(ctx, bad); !errors.Is(err, ErrNoSession) {
			t.Errorf("token %q: %v", bad, err)
		}
	}
}

func TestSetupCode(t *testing.T) {
	c := NewSetupCode()
	if len(c) != 24 || NormalizeSetupCode(c) == "" {
		t.Fatalf("code %q", c)
	}
	if NewSetupCode() == c {
		t.Fatal("codes repeat")
	}
	if got := NormalizeSetupCode("abcd efgh-jkmn pqrs-0il1"); got != "ABCDEFGHJKMNPQRS0111" {
		t.Fatalf("normalize = %q", got)
	}
	for _, bad := range []string{"", "ABCD", "ABCD-EFGH-JKMN-PQRS-TVWU"} {
		if NormalizeSetupCode(bad) != "" {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestCompleteSetup(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if needed, err := f.svc.SetupNeeded(ctx); !needed || err != nil {
		t.Fatalf("needed = %v %v", needed, err)
	}
	in := SetupInput{Code: "x", Email: "owner@example.invalid", Password: "correct horse", Name: "Owner", Timezone: "Europe/Berlin", MapTiles: "none"}
	if _, err := f.svc.CompleteSetup(ctx, in, "192.0.2.1"); !errors.Is(err, ErrBadSetupCode) {
		t.Fatalf("without an armed code: %v", err)
	}
	code := NewSetupCode()
	if !f.svc.ArmSetup(code) {
		t.Fatal("arm failed")
	}
	bad := in
	bad.Email, bad.Password, bad.Timezone, bad.Code = "no-at-sign", "short", "Mars/Olympus", code
	var inv *domain.InvalidError
	if _, err := f.svc.CompleteSetup(ctx, bad, "192.0.2.1"); !errors.As(err, &inv) || len(inv.Fields) != 3 {
		t.Fatalf("invalid input = %v", err)
	}
	in.Code = "0000-0000-0000-0000-0000"
	if _, err := f.svc.CompleteSetup(ctx, in, "192.0.2.1"); !errors.Is(err, ErrBadSetupCode) {
		t.Fatalf("wrong code: %v", err)
	}
	in.Code = " " + code[:5] + code[5:] + " "
	u, err := f.svc.CompleteSetup(ctx, in, "192.0.2.1")
	if err != nil || u.Role != domain.RoleAdmin || u.State != domain.UserActive || u.Name != "Owner" || f.done != 1 {
		t.Fatalf("setup = %+v, %v (done %d)", u, err, f.done)
	}
	if ok, _ := VerifyPassword(u.PasswordHash, "correct horse"); !ok {
		t.Fatal("password not stored")
	}
	tz, err := f.db.Settings().Get(ctx, config.KeyInstanceTimezone)
	if err != nil || tz.Value != `"Europe/Berlin"` {
		t.Fatalf("timezone setting = %+v %v", tz, err)
	}
	if _, err := f.svc.CompleteSetup(ctx, in, "192.0.2.1"); !errors.Is(err, ErrSetupDone) {
		t.Fatalf("second setup: %v", err)
	}
	if needed, _ := f.svc.SetupNeeded(ctx); needed {
		t.Fatal("still needed")
	}
}

func TestSetupNotNeededWithCLIAdmin(t *testing.T) {
	f := newFixture(t)
	f.user(t, "member@example.invalid", "correct horse", domain.RoleMember, domain.UserActive)
	if needed, _ := f.svc.SetupNeeded(t.Context()); !needed {
		t.Fatal("a member alone must not complete the setup")
	}
	f.user(t, "admin@example.invalid", "correct horse", domain.RoleAdmin, domain.UserActive)
	if needed, _ := f.svc.SetupNeeded(t.Context()); needed {
		t.Fatal("an administrator created offline must complete the setup")
	}
}

func TestSetupThrottle(t *testing.T) {
	f := newFixture(t)
	f.svc.ArmSetup(NewSetupCode())
	in := SetupInput{Code: "0000-0000-0000-0000-0000", Email: "owner@example.invalid", Password: "correct horse"}
	for i := 0; i < 5; i++ {
		if _, err := f.svc.CompleteSetup(t.Context(), in, "192.0.2.1"); !errors.Is(err, ErrBadSetupCode) {
			t.Fatal(err)
		}
	}
	_, _ = f.svc.CompleteSetup(t.Context(), in, "192.0.2.1")
	var te *ThrottledError
	if _, err := f.svc.CompleteSetup(t.Context(), in, "192.0.2.1"); !errors.As(err, &te) {
		t.Fatalf("not throttled: %v", err)
	}
}
