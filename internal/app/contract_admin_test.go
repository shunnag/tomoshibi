// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/routers/gorillamux"

	apispec "github.com/shunnag/tomoshibi/api"
	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/mailer"
	"github.com/shunnag/tomoshibi/internal/store"
)

// The contract of the administration, account and import endpoints (M3
// admin package), in a test of its own so that the packages that extend
// TestContract do not collide. Every operation listed here must be seen
// with each status, and every request and response is validated against
// api/openapi.yaml.
var adminImplemented = map[string][]int{
	"signup":              {202, 400, 403},
	"activateAccount":     {200, 400, 404},
	"forgotPassword":      {202, 400},
	"resetPassword":       {204, 400, 404},
	"acceptInvite":        {201, 400, 404, 409},
	"patchMe":             {200, 400, 401},
	"changePassword":      {204, 400, 401, 403, 429},
	"getUserKey":          {200, 401, 404},
	"regenerateUserKey":   {200, 401},
	"listMySessions":      {200, 401},
	"revokeMySession":     {204, 401, 404},
	"createImport":        {201, 400, 401, 404, 409, 415},
	"getImport":           {200, 401, 404},
	"commitImport":        {200, 400, 401, 404, 409},
	"rollbackImport":      {204, 401, 404},
	"adminListUsers":      {200, 400, 401, 403},
	"adminCreateUser":     {201, 400, 401, 403, 409},
	"adminPatchUser":      {200, 400, 401, 403, 404, 409},
	"adminDeleteUser":     {204, 401, 403, 404, 409},
	"adminResetLink":      {200, 401, 403, 404},
	"adminCreateInvite":   {201, 400, 401, 403, 409},
	"adminGetSettings":    {200, 401, 403},
	"adminPatchSettings":  {200, 400, 401, 403, 409},
	"adminSmtpTest":       {200, 400, 401, 403},
	"adminSystem":         {200, 401, 403},
	"adminListBackups":    {200, 401, 403},
	"adminCreateBackup":   {201, 401, 403},
	"adminGetBackup":      {200, 401, 403, 404},
	"adminDeleteBackup":   {204, 401, 403, 404},
	"adminImportChannels": {200, 400, 401, 403, 413},
}

// mailbox is a Mailer that keeps what it is asked to send.
type mailbox struct {
	mu   sync.Mutex
	msgs []mailer.Message
}

func (m *mailbox) Configured() bool { return true }

func (m *mailbox) Send(_ context.Context, msg mailer.Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.msgs = append(m.msgs, msg)
	return nil
}

func (m *mailbox) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.msgs)
}

// token returns the link token of the last message to to for path,
// waiting a little: account e-mail is sent after the answer.
func (m *mailbox) token(t *testing.T, to, path string) string {
	t.Helper()
	re := regexp.MustCompile(regexp.QuoteMeta(path) + `\?t=([0-9a-f]{64})`)
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		m.mu.Lock()
		for i := len(m.msgs) - 1; i >= 0; i-- {
			if m.msgs[i].To[0] != to {
				continue
			}
			if mm := re.FindStringSubmatch(m.msgs[i].Text); mm != nil {
				m.mu.Unlock()
				return mm[1]
			}
		}
		m.mu.Unlock()
	}
	t.Fatalf("no %s link mailed to %s", path, to)
	return ""
}

// adminEnv is an instance with a public URL, a mailbox and an owner.
type adminEnv struct {
	t     *testing.T
	a     *App
	clock *core.FakeClock
	mail  *mailbox
	ct    *contract
	base  string
	owner *client
	me    struct{ ID int64 }
}

var cheap = auth.Params{MemoryKiB: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32}

func newAdminEnv(t *testing.T) *adminEnv {
	t.Helper()
	return newAdminEnvWith(t, nil)
}

// newAdminEnvWith is newAdminEnv with options changed by opt (nil: none).
func newAdminEnvWith(t *testing.T, opt func(*Options)) *adminEnv {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + ln.Addr().String()
	e := &adminEnv{t: t, base: base, mail: &mailbox{},
		clock: core.NewFakeClock(time.Date(2026, 11, 30, 3, 0, 0, 0, time.UTC))}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	o := Options{DataDir: t.TempDir(), Clock: e.clock, Logger: quiet, Version: "test",
		PasswordParams: cheap, PublicURL: base, Mailer: e.mail}
	if opt != nil {
		opt(&o)
	}
	e.a, err = New(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.a.Close() })
	srv := &httptest.Server{Listener: ln, Config: &http.Server{Handler: e.a.Handler()}}
	srv.Start()
	t.Cleanup(srv.Close)
	doc, err := openapi3.NewLoader().LoadFromData(apispec.OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	doc.Servers = openapi3.Servers{{URL: base + "/api/t1"}}
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}
	e.ct = &contract{t: t, router: router, base: http.DefaultTransport, seen: map[string]map[int]bool{}}
	e.owner = e.client()
	code, _, err := e.a.SetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	e.owner.expect("POST", "/api/t1/setup", map[string]any{"code": code, "email": "owner@example.invalid",
		"password": "correct horse battery", "name": "Owner", "mapTiles": "none"}, nil, 201).json(t, &e.me)
	return e
}

func (e *adminEnv) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: e.t, base: e.base, hc: &http.Client{Transport: e.ct, Jar: jar}}
}

// user creates an account directly in the store and logs a client in.
func (e *adminEnv) user(email string, role domain.Role) (*client, domain.User) {
	e.t.Helper()
	hash, _ := e.a.native.auth.HashPassword(e.t.Context(), "member password")
	u, err := e.a.Store.Users().Create(e.t.Context(), store.UserCreate{Email: email, PasswordHash: hash, Role: role,
		State: domain.UserActive, Now: e.clock.Now()})
	if err != nil {
		e.t.Fatal(err)
	}
	c := e.client()
	c.expect("POST", "/api/t1/session", map[string]any{"email": email, "password": "member password"}, nil, 200)
	return c, u
}

// upload posts a data file as multipart/form-data.
func (c *client) upload(path, filename, content, zone string, hdr map[string]string) reply {
	c.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if zone != "" {
		_ = mw.WriteField("zone", zone)
	}
	fw, _ := mw.CreateFormFile("file", filename)
	_, _ = io.WriteString(fw, content)
	_ = mw.Close()
	h := map[string]string{"Content-Type": mw.FormDataContentType()}
	for k, v := range hdr {
		h[k] = v
	}
	return c.do("POST", path, buf.String(), h)
}

func (c *client) expectUpload(path, filename, content, zone string, hdr map[string]string, status int) reply {
	c.t.Helper()
	r := c.upload(path, filename, content, zone, hdr)
	if r.status != status {
		c.t.Fatalf("upload %s = %d, want %d: %s", path, r.status, status, r.body)
	}
	return r
}

const exportCSV = "\xef\xbb\xbfcreated,temperature,humidity,d3,d4,d5,d6,d7,d8,cmnt\r\n" +
	"2026-11-30T03:01:00.000Z,21.5,40,,,,,,,\r\n" +
	"2026-11-30T03:02:00.000Z,22,41,,,,,,,\"door, open\"\r\n"

func TestContractAdmin(t *testing.T) {
	e := newAdminEnv(t)
	owner := e.owner
	anon := e.client()
	member, mu := e.user("member@example.invalid", domain.RoleMember)
	// Steps share the clients, which report to t, so they are not subtests.
	step := func(_ string, fn func(t *testing.T)) { fn(t) }

	step("users", func(t *testing.T) {
		var page struct {
			Total int64
			Users []struct {
				ID          int64
				Email, Role string
				HasPassword bool
				Channels    int64
			}
		}
		owner.expect("GET", "/api/t1/admin/users", nil, nil, 200).json(t, &page)
		if page.Total != 2 || len(page.Users) != 2 || !page.Users[0].HasPassword {
			t.Fatalf("users %+v", page)
		}
		owner.expect("GET", "/api/t1/admin/users?q=member", nil, nil, 200).json(t, &page)
		if page.Total != 1 || page.Users[0].Email != "member@example.invalid" {
			t.Fatalf("search %+v", page)
		}
		owner.expect("GET", "/api/t1/admin/users?page=0", nil, invalid, 400)
		anon.expect("GET", "/api/t1/admin/users", nil, nil, 401)
		member.expect("GET", "/api/t1/admin/users", nil, nil, 403)

		var created struct {
			ID                      int64
			Role, State             string
			HasPassword, HasUserKey bool
		}
		owner.expect("POST", "/api/t1/admin/users", map[string]any{"email": "new@example.invalid", "name": "New",
			"password": "a fine password", "role": "viewer", "userKey": "user_key_example1"}, nil, 201).json(t, &created)
		if created.Role != "viewer" || created.State != "active" || !created.HasPassword || !created.HasUserKey {
			t.Fatalf("created %+v", created)
		}
		if r := owner.expect("POST", "/api/t1/admin/users", map[string]any{"email": "NEW@example.invalid"}, nil, 409); r.code(t) != "conflict" {
			t.Fatal(string(r.body))
		}
		owner.expect("POST", "/api/t1/admin/users", map[string]any{"email": "nope", "password": "password"}, invalid, 400)
		member.expect("POST", "/api/t1/admin/users", map[string]any{"email": "x@example.invalid"}, nil, 403)
		anon.expect("POST", "/api/t1/admin/users", map[string]any{"email": "x@example.invalid"}, nil, 401)
		var nopw struct {
			ID          int64
			HasPassword bool
		}
		owner.expect("POST", "/api/t1/admin/users", map[string]any{"email": "nopw@example.invalid"}, nil, 201).json(t, &nopw)
		if nopw.HasPassword {
			t.Fatal("password without one")
		}

		var patched struct {
			Role   string
			Quotas struct{ MaxCh, MaxBd *int64 }
		}
		path := fmt.Sprintf("/api/t1/admin/users/%d", created.ID)
		owner.expect("PATCH", path, map[string]any{"role": "member", "quotas": map[string]any{"maxCh": 3, "maxBd": nil}}, nil, 200).json(t, &patched)
		if patched.Role != "member" || patched.Quotas.MaxCh == nil || *patched.Quotas.MaxCh != 3 || patched.Quotas.MaxBd != nil {
			t.Fatalf("patched %+v", patched)
		}
		owner.expect("PATCH", path, map[string]any{"role": "god"}, invalid, 400)
		owner.expect("PATCH", "/api/t1/admin/users/999999", map[string]any{"name": "x"}, nil, 404)
		member.expect("PATCH", path, map[string]any{"name": "x"}, nil, 403)
		anon.expect("PATCH", path, map[string]any{"name": "x"}, nil, 401)
		self := fmt.Sprintf("/api/t1/admin/users/%d", e.me.ID)
		owner.expect("PATCH", self, map[string]any{"role": "member"}, nil, 409)
		owner.expect("PATCH", self, map[string]any{"state": "disabled"}, nil, 409)
		// A disabled account cannot log in; its sessions end.
		disabled, du := e.user("disabled@example.invalid", domain.RoleMember)
		owner.expect("PATCH", fmt.Sprintf("/api/t1/admin/users/%d", du.ID), map[string]any{"state": "disabled"}, nil, 200)
		disabled.expect("GET", "/api/t1/me", nil, nil, 401)

		var link struct {
			URL    string
			Mailed bool
		}
		owner.expect("POST", fmt.Sprintf("/api/t1/admin/users/%d/reset-link", nopw.ID), nil, nil, 200).json(t, &link)
		if !strings.HasPrefix(link.URL, e.base+"/password/reset?t=") || link.Mailed {
			t.Fatalf("reset link %+v", link)
		}
		token := strings.TrimPrefix(link.URL, e.base+"/password/reset?t=")
		anon.expect("POST", "/api/t1/password/reset", map[string]any{"token": token, "password": "nopw@example.invalid"}, invalid, 400)
		anon.expect("POST", "/api/t1/password/reset", map[string]any{"token": token, "password": "the new password"}, nil, 204)
		anon.expect("POST", "/api/t1/password/reset", map[string]any{"token": token, "password": "the new password"}, nil, 404)
		anon.expect("POST", "/api/t1/password/reset", map[string]any{"token": "x"}, invalid, 400)
		e.client().expect("POST", "/api/t1/session", map[string]any{"email": "nopw@example.invalid", "password": "the new password"}, nil, 200)
		owner.expect("POST", "/api/t1/admin/users/999999/reset-link", nil, nil, 404)
		member.expect("POST", fmt.Sprintf("/api/t1/admin/users/%d/reset-link", nopw.ID), nil, nil, 403)
		anon.expect("POST", fmt.Sprintf("/api/t1/admin/users/%d/reset-link", nopw.ID), nil, nil, 401)

		owner.expect("DELETE", self, nil, nil, 409)
		owner.expect("DELETE", path, nil, nil, 204)
		owner.expect("DELETE", path, nil, nil, 404)
		member.expect("DELETE", fmt.Sprintf("/api/t1/admin/users/%d", nopw.ID), nil, nil, 403)
		anon.expect("DELETE", fmt.Sprintf("/api/t1/admin/users/%d", nopw.ID), nil, nil, 401)
	})

	step("invites", func(t *testing.T) {
		var link struct {
			URL    string
			Mailed bool
		}
		owner.expect("POST", "/api/t1/admin/invites", map[string]any{"email": "guest@example.invalid", "role": "viewer"}, nil, 201).json(t, &link)
		if !link.Mailed || !strings.HasPrefix(link.URL, e.base+"/invite?t=") {
			t.Fatalf("invite %+v", link)
		}
		token := e.mail.token(t, "guest@example.invalid", "/invite")
		if !strings.HasSuffix(link.URL, token) {
			t.Fatal("the mailed link differs from the shown one")
		}
		owner.expect("POST", "/api/t1/admin/invites", map[string]any{"email": "member@example.invalid"}, nil, 409)
		owner.expect("POST", "/api/t1/admin/invites", map[string]any{"email": "x", "role": "viewer"}, invalid, 400)
		member.expect("POST", "/api/t1/admin/invites", map[string]any{"email": "y@example.invalid"}, nil, 403)
		anon.expect("POST", "/api/t1/admin/invites", map[string]any{"email": "y@example.invalid"}, nil, 401)

		guest := e.client()
		guest.expect("POST", "/api/t1/invites/accept", map[string]any{"token": token, "password": "password"}, invalid, 400)
		var me struct{ Role, Email, Name string }
		guest.expect("POST", "/api/t1/invites/accept", map[string]any{"token": token, "password": "guest password", "name": "Guest"}, nil, 201).json(t, &me)
		if me.Role != "viewer" || me.Email != "guest@example.invalid" || me.Name != "Guest" {
			t.Fatalf("accepted %+v", me)
		}
		guest.expect("GET", "/api/t1/me", nil, nil, 200)
		guest.expect("POST", "/api/t1/invites/accept", map[string]any{"token": token, "password": "guest password"}, nil, 404)
		guest.expect("POST", "/api/t1/invites/accept", map[string]any{"password": "guest password"}, invalid, 400)
		// The address was registered after the invitation was made.
		owner.expect("POST", "/api/t1/admin/invites", map[string]any{"email": "late@example.invalid"}, nil, 201)
		late := e.mail.token(t, "late@example.invalid", "/invite")
		owner.expect("POST", "/api/t1/admin/users", map[string]any{"email": "late@example.invalid"}, nil, 201)
		e.client().expect("POST", "/api/t1/invites/accept", map[string]any{"token": late, "password": "late password"}, nil, 409)
	})

	step("settings", func(t *testing.T) {
		var list []struct {
			Key, Tier      string
			Value          any
			Pinned, Secret bool
			Stored         bool
		}
		owner.expect("GET", "/api/t1/admin/settings", nil, nil, 200).json(t, &list)
		byKey := map[string]int{}
		for i, s := range list {
			byKey[s.Key] = i
		}
		if s := list[byKey["server.public_url"]]; s.Tier != "bootstrap" || !s.Pinned || s.Value != e.base {
			t.Fatalf("public url %+v", s)
		}
		if s := list[byKey["instance.name"]]; s.Tier != "runtime" || s.Value != "Tomoshibi" || s.Stored {
			t.Fatalf("instance.name %+v", s)
		}
		owner.expect("PATCH", "/api/t1/admin/settings", map[string]any{"instance.name": "灯 test", "smtp.host": "127.0.0.1",
			"smtp.from": "tomoshibi@example.invalid", "smtp.password": "s3cret", "quota.max_ch": 5}, nil, 200).json(t, &list)
		if e.a.Settings().String("instance.name") != "灯 test" || e.a.Settings().Int("quota.max_ch") != 5 {
			t.Fatal("the change did not take effect")
		}
		if s := list[byKey["smtp.password"]]; !s.Secret || !s.Stored || s.Value != "" {
			t.Fatalf("secret shown %+v", s)
		}
		row, _ := e.a.Store.Settings().Get(t.Context(), "smtp.password")
		if strings.Contains(row.Value, "s3cret") || !strings.Contains(row.Value, sealedPrefix) {
			t.Fatalf("stored in clear: %q", row.Value)
		}
		if got, err := e.a.openSetting(e.a.Settings().String("smtp.password")); err != nil || got != "s3cret" {
			t.Fatalf("open %q %v", got, err)
		}
		var meta struct{ Name string }
		anon.expect("GET", "/api/t1/meta", nil, nil, 200).json(t, &meta)
		if meta.Name != "灯 test" {
			t.Fatalf("meta name %q", meta.Name)
		}
		owner.expect("PATCH", "/api/t1/admin/settings", map[string]any{"quota.max_ch": nil}, nil, 200)
		if e.a.Settings().Int("quota.max_ch") != 100 {
			t.Fatal("null did not restore the default")
		}
		owner.expect("PATCH", "/api/t1/admin/settings", map[string]any{"server.public_url": "http://x.example.invalid"}, nil, 409)
		owner.expect("PATCH", "/api/t1/admin/settings", map[string]any{"no.such": 1}, nil, 400)
		owner.expect("PATCH", "/api/t1/admin/settings", map[string]any{"quota.max_ch": -1}, nil, 400)
		owner.expect("PATCH", "/api/t1/admin/settings", map[string]any{"auth.signup": "open", "smtp.host": nil}, nil, 400)
		for _, tz := range []string{"Mars/Base", "Local", ""} {
			owner.expect("PATCH", "/api/t1/admin/settings", map[string]any{"instance.timezone": tz}, nil, 400)
		}
		member.expect("GET", "/api/t1/admin/settings", nil, nil, 403)
		anon.expect("GET", "/api/t1/admin/settings", nil, nil, 401)
		member.expect("PATCH", "/api/t1/admin/settings", map[string]any{"instance.name": "x"}, nil, 403)
		anon.expect("PATCH", "/api/t1/admin/settings", map[string]any{"instance.name": "x"}, nil, 401)

		var res struct {
			OK     bool
			Detail string
		}
		before := e.mail.count()
		owner.expect("POST", "/api/t1/admin/smtp/test", map[string]any{"to": "owner@example.invalid"}, nil, 200).json(t, &res)
		if !res.OK || e.mail.count() != before+1 {
			t.Fatalf("smtp test %+v", res)
		}
		owner.expect("POST", "/api/t1/admin/smtp/test", map[string]any{"to": "nope"}, invalid, 400)
		member.expect("POST", "/api/t1/admin/smtp/test", map[string]any{"to": "owner@example.invalid"}, nil, 403)
		anon.expect("POST", "/api/t1/admin/smtp/test", map[string]any{"to": "owner@example.invalid"}, nil, 401)
	})

	step("signup and password reset", func(t *testing.T) {
		visitor := e.client()
		visitor.expect("POST", "/api/t1/signup", map[string]any{"email": "visitor@example.invalid", "password": "visitor password"}, nil, 403)
		owner.expect("PATCH", "/api/t1/admin/settings", map[string]any{"auth.signup": "open"}, nil, 200)
		visitor.expect("POST", "/api/t1/signup", map[string]any{"email": "not an address"}, invalid, 400)
		visitor.expect("POST", "/api/t1/signup", map[string]any{"email": "visitor@example.invalid"}, nil, 202)
		// A registered address gets the same answer and no new account.
		r := visitor.expect("POST", "/api/t1/signup", map[string]any{"email": "member@example.invalid"}, nil, 202)
		if strings.Contains(string(r.body), "link") {
			t.Fatalf("link in an anonymous answer: %s", r.body)
		}
		visitor.expect("POST", "/api/t1/session", map[string]any{"email": "visitor@example.invalid", "password": "visitor password"}, nil, 401)
		token := e.mail.token(t, "visitor@example.invalid", "/activate")
		visitor.expect("POST", "/api/t1/signup/activate", map[string]any{"token": "0123", "password": "visitor password"}, nil, 404)
		visitor.expect("POST", "/api/t1/signup/activate", map[string]any{}, invalid, 400)
		visitor.expect("POST", "/api/t1/signup/activate", map[string]any{"token": token, "password": "password"}, nil, 400) // the policy applies
		var me struct{ Email, Role string }
		visitor.expect("POST", "/api/t1/signup/activate", map[string]any{"token": token, "password": "visitor password"}, nil, 200).json(t, &me)
		if me.Email != "visitor@example.invalid" || me.Role != "member" {
			t.Fatalf("activated %+v", me)
		}
		visitor.expect("GET", "/api/t1/me", nil, nil, 200)
		e.clock.Advance(time.Hour) // forget the sign-up throttle

		before := e.mail.count()
		r = anon.expect("POST", "/api/t1/password/forgot", map[string]any{"email": "nobody@example.invalid"}, nil, 202)
		if strings.Contains(string(r.body), "link") || e.mail.count() != before {
			t.Fatalf("forgot for an unknown address: %s", r.body)
		}
		anon.expect("POST", "/api/t1/password/forgot", map[string]any{"email": "visitor@example.invalid"}, nil, 202)
		anon.expect("POST", "/api/t1/password/forgot", map[string]any{"email": "no"}, invalid, 400)
		reset := e.mail.token(t, "visitor@example.invalid", "/password/reset")
		anon.expect("POST", "/api/t1/password/reset", map[string]any{"token": reset, "password": "another visitor password"}, nil, 204)
		visitor.expect("GET", "/api/t1/me", nil, nil, 401) // sessions end at a reset
		visitor.expect("POST", "/api/t1/session", map[string]any{"email": "visitor@example.invalid", "password": "another visitor password"}, nil, 200)
		owner.expect("PATCH", "/api/t1/admin/settings", map[string]any{"auth.signup": nil}, nil, 200)
		e.clock.Advance(time.Hour)
	})

	step("profile", func(t *testing.T) {
		var me struct{ Name, Locale string }
		member.expect("PATCH", "/api/t1/me", map[string]any{"name": "メンバー", "locale": "en"}, nil, 200).json(t, &me)
		if me.Name != "メンバー" || me.Locale != "en" {
			t.Fatalf("patched %+v", me)
		}
		member.expect("PATCH", "/api/t1/me", map[string]any{"locale": "fr"}, invalid, 400)
		anon.expect("PATCH", "/api/t1/me", map[string]any{"name": "x"}, nil, 401)

		member.expect("GET", "/api/t1/me/user-key", nil, nil, 404)
		var key struct{ UserKey string }
		member.expect("POST", "/api/t1/me/user-key", nil, nil, 200).json(t, &key)
		if len(key.UserKey) != 18 {
			t.Fatalf("key %q", key.UserKey)
		}
		var again struct{ UserKey string }
		member.expect("GET", "/api/t1/me/user-key", nil, nil, 200).json(t, &again)
		if again.UserKey != key.UserKey {
			t.Fatal("revealed key differs")
		}
		anon.expect("GET", "/api/t1/me/user-key", nil, nil, 401)
		anon.expect("POST", "/api/t1/me/user-key", nil, nil, 401)

		second := e.client()
		second.expect("POST", "/api/t1/session", map[string]any{"email": "member@example.invalid", "password": "member password"}, nil, 200)
		var sessions []struct {
			ID      string
			Current bool
		}
		member.expect("GET", "/api/t1/me/sessions", nil, nil, 200).json(t, &sessions)
		if len(sessions) != 2 {
			t.Fatalf("sessions %+v", sessions)
		}
		other := ""
		for _, s := range sessions {
			if !s.Current {
				other = s.ID
			}
		}
		owner.expect("DELETE", "/api/t1/me/sessions/"+other, nil, nil, 404) // another user's session
		member.expect("DELETE", "/api/t1/me/sessions/"+other, nil, nil, 204)
		member.expect("DELETE", "/api/t1/me/sessions/"+other, nil, nil, 404)
		second.expect("GET", "/api/t1/me", nil, nil, 401)
		anon.expect("GET", "/api/t1/me/sessions", nil, nil, 401)
		anon.expect("DELETE", "/api/t1/me/sessions/"+other, nil, nil, 401)

		third := e.client()
		third.expect("POST", "/api/t1/session", map[string]any{"email": "member@example.invalid", "password": "member password"}, nil, 200)
		member.expect("POST", "/api/t1/me/password", map[string]any{"current": "member password", "password": "password"}, invalid, 400)
		member.expect("POST", "/api/t1/me/password", map[string]any{"current": "wrong", "password": "a new member password"}, nil, 403)
		member.expect("POST", "/api/t1/me/password", map[string]any{"current": "member password", "password": "a new member password"}, nil, 204)
		third.expect("GET", "/api/t1/me", nil, nil, 401) // other sessions end
		member.expect("GET", "/api/t1/me", nil, nil, 200)
		anon.expect("POST", "/api/t1/me/password", map[string]any{"current": "x", "password": "long enough password"}, nil, 401)
		for range 6 {
			member.expect("POST", "/api/t1/me/password", map[string]any{"current": "wrong", "password": "another new password"}, nil, 403)
		}
		member.expect("POST", "/api/t1/me/password", map[string]any{"current": "wrong", "password": "another new password"}, nil, 429)
		e.clock.Advance(time.Hour)
	})

	step("data import", func(t *testing.T) {
		var ch struct{ ID int64 }
		member.expect("POST", "/api/t1/channels", nil, nil, 201).json(t, &ch)
		path := fmt.Sprintf("/api/t1/channels/%d/imports", ch.ID)
		var b struct {
			ID      int64
			State   string
			Rows    int64
			Dialect string
			Fields  []string
			Preview []struct {
				Values  map[string]float64
				Comment string
			}
			ErrorCount int
			Skipped    int64
		}
		member.expectUpload(path, "data70001.csv", exportCSV, "Asia/Tokyo", nil, 201).json(t, &b)
		if b.State != "preview" || b.Rows != 2 || b.Dialect != "ambient-2024" || len(b.Preview) != 2 || b.Fields[0] != "temperature" ||
			b.Preview[1].Comment != "door, open" || b.Preview[0].Values["d1"] != 21.5 {
			t.Fatalf("preview %+v", b)
		}
		if n, _ := e.a.Store.Points().Count(t.Context(), ch.ID); n != 0 {
			t.Fatalf("%d preview rows reached the channel", n)
		}
		ip := fmt.Sprintf("/api/t1/imports/%d", b.ID)
		member.expect("GET", ip, nil, nil, 200)
		owner.expect("GET", ip, nil, nil, 200) // administrators see every import
		guest, _ := e.user("other@example.invalid", domain.RoleMember)
		guest.expect("GET", ip, nil, nil, 404)
		guest.expect("POST", ip+"/commit", nil, nil, 404)
		guest.expect("DELETE", ip, nil, nil, 404)
		guest.expectUpload(path, "x.csv", exportCSV, "", nil, 404)
		anon.expect("GET", ip, nil, nil, 401)
		anon.expect("POST", ip+"/commit", nil, nil, 401)
		anon.expect("DELETE", ip, nil, nil, 401)
		anon.expectUpload(path, "x.csv", exportCSV, "", nil, 401)
		member.expect("POST", path, map[string]any{"file": "x"}, invalid, 415)
		member.expectUpload(path, "bad.csv", "time,a\r\n1,2\r\n", "", nil, 400)
		member.expectUpload(path, "bad.csv", exportCSV, "Mars/Base", nil, 400)

		member.expect("POST", ip+"/commit", map[string]any{"fieldNames": "yes"}, invalid, 400)
		member.expect("POST", ip+"/commit", map[string]any{"fieldNames": true}, nil, 200).json(t, &b)
		if b.State != "committed" || b.Rows != 2 || b.Skipped != 0 {
			t.Fatalf("committed %+v", b)
		}
		member.expect("POST", ip+"/commit", nil, nil, 409)
		member.expectUpload(path, "again.csv", exportCSV, "", nil, 409)
		r := member.expect("GET", fmt.Sprintf("/api/t1/channels/%d/export.csv", ch.ID), nil, nil, 200)
		if string(r.body) != exportCSV {
			t.Fatalf("round trip:\n%q\nwant\n%q", r.body, exportCSV)
		}
		member.expect("DELETE", ip, nil, nil, 204)
		if n, _ := e.a.Store.Points().Count(t.Context(), ch.ID); n != 0 {
			t.Fatalf("%d rows after the rollback", n)
		}
		member.expect("GET", "/api/t1/imports/999999", nil, nil, 404)
		member.expect("DELETE", "/api/t1/imports/999999", nil, nil, 404)
		member.expect("POST", "/api/t1/imports/999999/commit", nil, nil, 404)
		// After the rollback the same file can be imported again.
		member.expectUpload(path, "data70001.csv", exportCSV, "", nil, 201)
	})

	step("system and backups", func(t *testing.T) {
		var sys struct {
			Version      string
			Schema       int
			Users        int64
			DataDirBytes int64
		}
		owner.expect("GET", "/api/t1/admin/system", nil, nil, 200).json(t, &sys)
		if sys.Version != "test" || sys.Schema < 1 || sys.Users < 2 || sys.DataDirBytes <= 0 {
			t.Fatalf("system %+v", sys)
		}
		member.expect("GET", "/api/t1/admin/system", nil, nil, 403)
		anon.expect("GET", "/api/t1/admin/system", nil, nil, 401)

		var b struct {
			Name  string
			Bytes int64
			Kind  string
		}
		owner.expect("POST", "/api/t1/admin/backups", nil, nil, 201).json(t, &b)
		if !strings.HasSuffix(b.Name, "-manual.tar.gz") || b.Bytes <= 0 || b.Kind != "manual" {
			t.Fatalf("backup %+v", b)
		}
		var list []struct{ Name string }
		owner.expect("GET", "/api/t1/admin/backups", nil, nil, 200).json(t, &list)
		if len(list) != 1 || list[0].Name != b.Name {
			t.Fatalf("list %+v", list)
		}
		r := owner.expect("GET", "/api/t1/admin/backups/"+b.Name, nil, nil, 200)
		if int64(len(r.body)) != b.Bytes || r.header.Get("Content-Type") != "application/gzip" ||
			!strings.Contains(r.header.Get("Content-Disposition"), b.Name) || !bytes.HasPrefix(r.body, []byte{0x1f, 0x8b}) {
			t.Fatalf("download %d bytes %v", len(r.body), r.header)
		}
		owner.expect("GET", "/api/t1/admin/backups/tomoshibi.db", nil, nil, 404)
		owner.expect("GET", "/api/t1/admin/backups/tomoshibi-20261129-000000Z-manual.tar.gz", nil, nil, 404)
		member.expect("GET", "/api/t1/admin/backups/"+b.Name, nil, nil, 403)
		anon.expect("GET", "/api/t1/admin/backups/"+b.Name, nil, nil, 401)
		member.expect("GET", "/api/t1/admin/backups", nil, nil, 403)
		anon.expect("GET", "/api/t1/admin/backups", nil, nil, 401)
		member.expect("POST", "/api/t1/admin/backups", nil, nil, 403)
		anon.expect("POST", "/api/t1/admin/backups", nil, nil, 401)
		member.expect("DELETE", "/api/t1/admin/backups/"+b.Name, nil, nil, 403)
		anon.expect("DELETE", "/api/t1/admin/backups/"+b.Name, nil, nil, 401)
		owner.expect("DELETE", "/api/t1/admin/backups/"+b.Name, nil, nil, 204)
		owner.expect("DELETE", "/api/t1/admin/backups/"+b.Name, nil, nil, 404)
	})

	step("channel import", func(t *testing.T) {
		var rep struct {
			Items []struct {
				Kind, Result, Message string
				ID                    int64
				Warnings              []string
			}
		}
		body := map[string]any{"channels": []map[string]any{
			{"id": 70001, "owner": "member@example.invalid", "writeKey": "a1b2c3d4e5f60718", "name": "Greenhouse",
				"fields": []string{"temperature"}, "deviceKeys": []string{"AA:BB:CC:DD:EE:01"}, "userKey": "user_key_example2"},
			{"id": 70002, "owner": "imported@example.invalid", "writeKey": "legacy-key-2", "readKey": "b2c3d4e5f6071829"},
			{"id": 70001, "owner": "member@example.invalid", "writeKey": "a1b2c3d4e5f60718"},
		}}
		owner.expect("POST", "/api/t1/admin/import/channels", body, nil, 200).json(t, &rep)
		results := []string{}
		for _, it := range rep.Items {
			results = append(results, fmt.Sprintf("%s:%d:%s", it.Kind, it.ID, it.Result))
		}
		if len(rep.Items) != 4 || rep.Items[0].Result != "created" || rep.Items[1].Kind != "user" || rep.Items[2].Result != "created" ||
			len(rep.Items[2].Warnings) == 0 || rep.Items[3].Result != "rejected" {
			t.Fatalf("report %v %+v", results, rep)
		}
		c, err := e.a.Store.Channels().Get(t.Context(), 70001)
		if err != nil || c.UserID != mu.ID || c.WriteKey != "a1b2c3d4e5f60718" || c.Fields[0].Name != "temperature" || len(c.DevKeys) != 1 || c.DefaultBoard == 0 {
			t.Fatalf("imported channel %+v %v", c, err)
		}
		// A device posts with the imported key.
		resp, err := http.Post(e.base+"/api/v2/channels/70001/data", "application/json", strings.NewReader(`{"writeKey":"a1b2c3d4e5f60718","d1":1}`))
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("ingest with the imported key: %v %v", resp, err)
		}
		_ = resp.Body.Close()
		manifest := "ch,owner,writeKey,name\r\n70003,member@example.invalid,c3d4e5f607182930,from csv\r\n"
		owner.expect("POST", "/api/t1/admin/import/channels", map[string]any{"manifest": manifest}, nil, 200).json(t, &rep)
		if len(rep.Items) != 1 || rep.Items[0].Result != "created" || rep.Items[0].ID != 70003 {
			t.Fatalf("manifest report %+v", rep)
		}
		owner.expect("POST", "/api/t1/admin/import/channels", map[string]any{"manifest": "ch,owner\r\n"}, invalid, 400)
		owner.expect("POST", "/api/t1/admin/import/channels", map[string]any{"manifest": strings.Repeat("\"", 40_000)}, nil, 413)
		// An owner made for a rejected item is removed again.
		owner.expect("POST", "/api/t1/admin/import/channels", map[string]any{"channels": []map[string]any{
			{"id": 70001, "owner": "typo@example.invalid", "writeKey": "a1b2c3d4e5f60718"}}}, nil, 200).json(t, &rep)
		if len(rep.Items) != 1 || rep.Items[0].Result != "rejected" {
			t.Fatalf("conflict report %+v", rep)
		}
		if _, err := e.a.Store.Users().ByEmail(t.Context(), "typo@example.invalid"); err == nil {
			t.Fatal("the owner of a rejected item was left behind")
		}
		owner.expect("POST", "/api/t1/admin/import/channels", map[string]any{}, invalid, 400)
		member.expect("POST", "/api/t1/admin/import/channels", body, nil, 403)
		anon.expect("POST", "/api/t1/admin/import/channels", body, nil, 401)
	})

	step("expiry and abandoned previews", func(t *testing.T) {
		var u struct{ ID int64 }
		owner.expect("POST", "/api/t1/admin/users", map[string]any{"email": "expiry@example.invalid"}, nil, 201).json(t, &u)
		var link struct{ URL string }
		owner.expect("POST", fmt.Sprintf("/api/t1/admin/users/%d/reset-link", u.ID), nil, nil, 200).json(t, &link)
		reset := link.URL[strings.Index(link.URL, "?t=")+3:]
		owner.expect("POST", "/api/t1/admin/invites", map[string]any{"email": "later@example.invalid"}, nil, 201).json(t, &link)
		invite := link.URL[strings.Index(link.URL, "?t=")+3:]
		e.clock.Advance(25 * time.Hour)
		anon.expect("POST", "/api/t1/password/reset", map[string]any{"token": reset, "password": "expired password"}, nil, 404)
		e.client().expect("POST", "/api/t1/invites/accept", map[string]any{"token": invite, "password": "later password"}, nil, 201)
		owner.expect("POST", "/api/t1/admin/invites", map[string]any{"email": "late2@example.invalid"}, nil, 201).json(t, &link)
		invite = link.URL[strings.Index(link.URL, "?t=")+3:]
		e.clock.Advance(7*24*time.Hour + time.Minute)
		e.client().expect("POST", "/api/t1/invites/accept", map[string]any{"token": invite, "password": "late2 password"}, nil, 404)

		// A preview that was never committed does not block the same file.
		var ch struct{ ID int64 }
		owner.expect("POST", "/api/t1/channels", nil, nil, 201).json(t, &ch)
		path := fmt.Sprintf("/api/t1/channels/%d/imports", ch.ID)
		var first, second struct{ ID int64 }
		owner.expectUpload(path, "a.csv", exportCSV, "", nil, 201).json(t, &first)
		owner.expectUpload(path, "a.csv", exportCSV, "", nil, 201).json(t, &second)
		if first.ID == second.ID {
			t.Fatal("the abandoned preview was not replaced")
		}
		owner.expect("GET", fmt.Sprintf("/api/t1/imports/%d", first.ID), nil, nil, 404)
		owner.expect("POST", fmt.Sprintf("/api/t1/imports/%d/commit", second.ID), nil, nil, 200)
	})

	var missing []string
	for op, statuses := range adminImplemented {
		for _, s := range statuses {
			if !e.ct.seen[op][s] {
				missing = append(missing, fmt.Sprintf("%s %d", op, s))
			}
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("not exercised: %s", strings.Join(missing, ", "))
	}
}

// TestContractAdminOperationsExist keeps adminImplemented in step with the
// document.
func TestContractAdminOperationsExist(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromData(apispec.OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	ops := map[string]bool{}
	for _, item := range doc.Paths.Map() {
		for _, op := range item.Operations() {
			ops[op.OperationID] = true
		}
	}
	for op := range adminImplemented {
		if !ops[op] {
			t.Errorf("%s is not in api/openapi.yaml", op)
		}
	}
}
