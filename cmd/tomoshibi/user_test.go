// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

// TestUserPassword: "tomoshibi user password" sets a new password while the
// server is stopped, the administrator's way back in when no login works
// (no mail, no other administrator, or a login count of the account that
// holds): the old password stops working, every session and reset link of
// the user ends, and the other users are not touched.
func TestUserPassword(t *testing.T) {
	dir := newData(t)
	ctx := t.Context()
	now := time.Now()
	resetHash := auth.HashToken("an outstanding reset link")
	withStore(t, dir, func(db *sqlite.DB) {
		u, err := db.Users().ByEmail(ctx, taro)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Sessions().Create(ctx, domain.Session{IDHash: auth.HashToken("a browser session"), UserID: u.ID,
			Kind: domain.SessionFull, Created: now, LastSeen: now, Expires: now.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		if err := db.Users().CreateToken(ctx, domain.UserToken{TokenHash: resetHash, Kind: domain.TokenReset, UserID: u.ID,
			Expires: now.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
	})
	out := mustCLI(t, "a brand new password\n", "user", "password", "--data", dir, "--email", taro, "--password-stdin")
	for _, w := range []string{"password changed", "email:   " + taro, "sessions ended: 1"} {
		if !strings.Contains(out, w) {
			t.Errorf("output lacks %q:\n%s", w, out)
		}
	}
	withStore(t, dir, func(db *sqlite.DB) {
		u, err := db.Users().ByEmail(ctx, taro)
		if err != nil {
			t.Fatal(err)
		}
		if !verifyPHC(t, u.PasswordHash, "a brand new password") || verifyPHC(t, u.PasswordHash, password) {
			t.Error("the new password is not the one that works")
		}
		if u.State != domain.UserActive || u.Role != domain.RoleAdmin {
			t.Errorf("state %s, role %s changed", u.State, u.Role)
		}
		if list, err := db.Sessions().ListByUser(ctx, u.ID); err != nil || len(list) != 0 {
			t.Errorf("sessions after the change: %d, %v", len(list), err)
		}
		if _, err := db.Users().PeekToken(ctx, resetHash, domain.TokenReset, now); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("reset link after the change: %v", err)
		}
		h, err := db.Users().ByEmail(ctx, hanako)
		if err != nil || !verifyPHC(t, h.PasswordHash, password) {
			t.Errorf("another user was touched: %v", err)
		}
	})

	failCLI(t, 1, "a brand new password\n", []string{"user", "password", "--data", dir, "--email", "nobody@example.invalid", "--password-stdin"},
		"nobody@example.invalid")
	failCLI(t, 1, "short\n", []string{"user", "password", "--data", dir, "--email", taro, "--password-stdin"}, "at least")
	failCLI(t, 2, "", []string{"user", "password", "--data", dir, "--password-stdin"}, "--email is required")
	failCLI(t, 2, "", []string{"user", "password", "--data", dir, "--email", taro}, "--password-stdin is required")
	missing := filepath.Join(dir, "missing")
	failCLI(t, 1, "a brand new password\n", []string{"user", "password", "--data", missing, "--email", taro, "--password-stdin"},
		"no Tomoshibi data")
	if _, err := os.Stat(missing); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a mistyped --data was created: %v", err)
	}
}
