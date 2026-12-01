// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/shunnag/tomoshibi/internal/domain"
)

// TestAdminAuthorization: every administrator route answers 401 without a
// session and 403 to members and viewers; the account and import routes
// need a session and answer 404 for another user's objects (the ids are
// not probed).
func TestAdminAuthorization(t *testing.T) {
	e := newAdminEnv(t)
	anon := e.client()
	member, mu := e.user("member@example.invalid", domain.RoleMember)
	viewer, _ := e.user("viewer@example.invalid", domain.RoleViewer)
	other, _ := e.user("other@example.invalid", domain.RoleMember)

	// Objects of the member: a channel with an import, a session.
	var ch struct{ ID int64 }
	member.expect("POST", "/api/t1/channels", nil, nil, 201).json(t, &ch)
	var batch struct{ ID int64 }
	member.expectUpload(fmt.Sprintf("/api/t1/channels/%d/imports", ch.ID), "a.csv", exportCSV, "", nil, 201).json(t, &batch)
	var sessions []struct{ ID string }
	member.expect("GET", "/api/t1/me/sessions", nil, nil, 200).json(t, &sessions)
	var backup struct{ Name string }
	e.owner.expect("POST", "/api/t1/admin/backups", nil, nil, 201).json(t, &backup)

	userPath := fmt.Sprintf("/api/t1/admin/users/%d", mu.ID)
	admin := []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/t1/admin/users", nil},
		{"POST", "/api/t1/admin/users", map[string]any{"email": "x@example.invalid"}},
		{"PATCH", userPath, map[string]any{"role": "admin"}},
		{"DELETE", userPath, nil},
		{"POST", userPath + "/reset-link", nil},
		{"POST", "/api/t1/admin/invites", map[string]any{"email": "y@example.invalid"}},
		{"GET", "/api/t1/admin/settings", nil},
		{"PATCH", "/api/t1/admin/settings", map[string]any{"instance.name": "x"}},
		{"POST", "/api/t1/admin/smtp/test", map[string]any{"to": "z@example.invalid"}},
		{"GET", "/api/t1/admin/system", nil},
		{"GET", "/api/t1/admin/backups", nil},
		{"POST", "/api/t1/admin/backups", nil},
		{"GET", "/api/t1/admin/backups/" + backup.Name, nil},
		{"DELETE", "/api/t1/admin/backups/" + backup.Name, nil},
		{"POST", "/api/t1/admin/import/channels", map[string]any{"channels": []map[string]any{{"id": 70001, "owner": "member@example.invalid", "writeKey": "a1b2c3d4e5f60718"}}}},
	}
	for _, rt := range admin {
		for _, c := range []struct {
			who    string
			cl     *client
			status int
		}{{"anonymous", anon, 401}, {"member", member, 403}, {"viewer", viewer, 403}} {
			if r := c.cl.do(rt.method, rt.path, rt.body, nil); r.status != c.status {
				t.Errorf("%s %s as %s = %d, want %d: %s", rt.method, rt.path, c.who, r.status, c.status, r.body)
			}
		}
	}
	// Nothing changed meanwhile.
	if u, err := e.a.Store.Users().Get(t.Context(), mu.ID); err != nil || u.Role != domain.RoleMember {
		t.Fatalf("member after the attempts: %+v %v", u, err)
	}
	if _, err := e.a.Store.Channels().Get(t.Context(), 70001); err == nil {
		t.Fatal("a member imported a channel")
	}

	own := []struct {
		method, path string
		body         any
	}{
		{"GET", fmt.Sprintf("/api/t1/imports/%d", batch.ID), nil},
		{"POST", fmt.Sprintf("/api/t1/imports/%d/commit", batch.ID), nil},
		{"DELETE", fmt.Sprintf("/api/t1/imports/%d", batch.ID), nil},
		{"DELETE", "/api/t1/me/sessions/" + sessions[0].ID, nil},
	}
	for _, rt := range own {
		for _, c := range []struct {
			who    string
			cl     *client
			status int
		}{{"anonymous", anon, 401}, {"another member", other, 404}, {"a viewer", viewer, 404}} {
			if r := c.cl.do(rt.method, rt.path, rt.body, nil); r.status != c.status {
				t.Errorf("%s %s as %s = %d, want %d: %s", rt.method, rt.path, c.who, r.status, c.status, r.body)
			}
		}
	}
	upload := fmt.Sprintf("/api/t1/channels/%d/imports", ch.ID)
	for _, c := range []struct {
		who    string
		cl     *client
		status int
	}{{"anonymous", anon, 401}, {"another member", other, 404}, {"a viewer", viewer, 404}} {
		if r := c.cl.upload(upload, "b.csv", exportCSV, "", nil); r.status != c.status {
			t.Errorf("upload as %s = %d, want %d: %s", c.who, r.status, c.status, r.body)
		}
	}
	for _, rt := range []struct{ method, path string }{
		{"PATCH", "/api/t1/me"}, {"POST", "/api/t1/me/password"}, {"GET", "/api/t1/me/user-key"},
		{"POST", "/api/t1/me/user-key"}, {"GET", "/api/t1/me/sessions"},
	} {
		if r := anon.do(rt.method, rt.path, nil, invalid); r.status != 401 {
			t.Errorf("%s %s without a session = %d", rt.method, rt.path, r.status)
		}
	}
	// The member's objects are intact and still usable by the member.
	member.expect("GET", fmt.Sprintf("/api/t1/imports/%d", batch.ID), nil, nil, 200)
	member.expect("GET", "/api/t1/me/sessions", nil, nil, 200)
	// Cross-site and header-less state changes are refused before routing.
	e.owner.expect("POST", "/api/t1/admin/backups", nil, map[string]string{"X-Tomoshibi-Request": ""}, 403)
	e.owner.expect("PATCH", "/api/t1/admin/settings", map[string]any{"instance.name": "x"}, map[string]string{"Origin": "http://evil.example.invalid"}, 403)
	if r := e.owner.upload(upload, "c.csv", exportCSV, "", map[string]string{"Origin": "http://evil.example.invalid"}); r.status != 403 {
		t.Errorf("cross-origin upload = %d", r.status)
	}
	// Multipart is accepted on the upload route only (checked by the
	// guard, outside the contract: 415 is not declared per operation).
	req, _ := http.NewRequest("POST", e.base+"/api/t1/admin/import/channels", strings.NewReader("--x\r\n\r\n--x--\r\n"))
	req.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	req.Header.Set("X-Tomoshibi-Request", "1")
	req.Header.Set("Origin", e.base)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 415 {
		t.Errorf("multipart on another route = %d", resp.StatusCode)
	}
}
