// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

func newQuietApp(t *testing.T, dir string) *App {
	t.Helper()
	a, err := New(t.Context(), Options{DataDir: dir, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		PasswordParams: auth.Params{MemoryKiB: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32}})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// TestSetupCodeFile: the code survives a restart through setup-code.txt
// (mode 0600) and disappears once an administrator exists, also one made
// offline as "tomoshibi user create --admin" does.
func TestSetupCodeFile(t *testing.T) {
	dir := t.TempDir()
	a := newQuietApp(t, dir)
	code, needed, err := a.SetupCode(t.Context())
	if err != nil || !needed || auth.NormalizeSetupCode(code) == "" {
		t.Fatalf("first start: %q %v %v", code, needed, err)
	}
	path := filepath.Join(dir, SetupCodeFile)
	fi, err := os.Stat(path)
	if err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("setup code file: %v %v", fi, err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}

	a = newQuietApp(t, dir)
	again, needed, err := a.SetupCode(t.Context())
	if err != nil || !needed || again != code {
		t.Fatalf("after a restart: %q (want %q) %v %v", again, code, needed, err)
	}
	if _, err := a.Store.Users().Create(t.Context(), store.UserCreate{Email: "cli@example.invalid", Role: domain.RoleAdmin,
		State: domain.UserActive, PasswordHash: auth.HashPassword("correct horse battery", auth.Params{MemoryKiB: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32}),
		Now: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}

	a = newQuietApp(t, dir)
	t.Cleanup(func() { _ = a.Close() })
	if code, needed, err := a.SetupCode(t.Context()); err != nil || needed || code != "" {
		t.Fatalf("with an administrator: %q %v %v", code, needed, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("setup code file left behind: %v", err)
	}
	// The administrator made offline logs in through the web UI.
	req := httptest.NewRequest("POST", "/api/t1/session", strings.NewReader(`{"email":"cli@example.invalid","password":"correct horse battery"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tomoshibi-Request", "1")
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || len(rec.Result().Cookies()) != 1 {
		t.Fatalf("login of the offline administrator: %d %s", rec.Code, rec.Body)
	}
}

// TestDefaultChartsAtArrival: the first accepted data creates the default
// charts before anybody opens the board, without changing the device
// response.
func TestDefaultChartsAtArrival(t *testing.T) {
	a := newQuietApp(t, t.TempDir())
	t.Cleanup(func() { _ = a.Close() })
	ctx := t.Context()
	u, err := a.Store.Users().Create(ctx, store.UserCreate{Email: "owner@example.invalid", Role: domain.RoleMember, Now: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	v, err := a.native.channels.Create(ctx, domain.Actor{UserID: u.ID, Role: u.Role, Session: domain.SessionFull}, coreChannelInput())
	if err != nil {
		t.Fatal(err)
	}
	c := v.Channel
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/v2/channels/"+itoa(c.ID)+"/data",
			strings.NewReader(`{"writeKey":"`+c.WriteKey+`",`+body+`}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		a.Handler().ServeHTTP(rec, req)
		return rec
	}
	// A point without fields leaves the board waiting.
	if rec := post(`"lat":35.5,"lng":139.5`); rec.Code != 200 || rec.Body.String() != "OK" {
		t.Fatalf("location only: %d %q", rec.Code, rec.Body)
	}
	if charts, _ := a.Store.Boards().Charts(ctx, c.DefaultBoard); len(charts) != 0 {
		t.Fatalf("%d charts after a point without fields", len(charts))
	}
	if rec := post(`"d1":1,"d4":2`); rec.Code != 200 || rec.Body.String() != "OK" {
		t.Fatalf("ingest: %d %q", rec.Code, rec.Body)
	}
	charts, err := a.Store.Boards().Charts(ctx, c.DefaultBoard)
	if err != nil || len(charts) != 2 {
		t.Fatalf("charts after the first data: %d %v", len(charts), err)
	}
	if rec := post(`"d1":3`); rec.Code != 200 {
		t.Fatalf("second ingest: %d", rec.Code)
	}
	if charts, _ := a.Store.Boards().Charts(ctx, c.DefaultBoard); len(charts) != 2 {
		t.Fatalf("charts after more data: %d", len(charts))
	}
}
