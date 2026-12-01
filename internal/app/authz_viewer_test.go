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

// TestViewerReadsOnlyOwnObjects: an account demoted to viewer keeps
// reading the channels, imports, monitors and notification targets it
// owns, but every change of them is refused (403), on /api/t1 and through
// the device API's user-key deletion.
func TestViewerReadsOnlyOwnObjects(t *testing.T) {
	e := newAdminEnv(t)
	member, mu := e.user("member@example.invalid", domain.RoleMember)
	var ch struct{ ID int64 }
	member.expect("POST", "/api/t1/channels", nil, nil, 201).json(t, &ch)
	chPath := fmt.Sprintf("/api/t1/channels/%d", ch.ID)
	var batch struct{ ID int64 }
	member.expectUpload(chPath+"/imports", "a.csv", exportCSV, "", nil, 201).json(t, &batch)
	var target struct{ ID int64 }
	member.expect("POST", "/api/t1/notify-targets", map[string]any{"name": "t", "service": "slack", "param": "https://hooks.example.invalid/x"}, nil, 201).json(t, &target)
	tPath := fmt.Sprintf("/api/t1/notify-targets/%d", target.ID)
	rule := map[string]any{"field": "d1", "num": 1, "calc": "max", "eval": "ge", "val1": 1}
	member.expect("POST", chPath+"/monitors/data", rule, nil, 201)
	member.expect("PUT", chPath+"/monitors/alive", map[string]any{"minutes": 10}, nil, 200)
	var key struct{ UserKey string }
	member.expect("POST", "/api/t1/me/user-key", nil, nil, 200).json(t, &key)

	e.owner.expect("PATCH", fmt.Sprintf("/api/t1/admin/users/%d", mu.ID), map[string]any{"role": "viewer"}, nil, 200)

	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{"PATCH", chPath, map[string]any{"name": "renamed"}},
		{"GET", chPath + "/keys", nil}, // the write key is a write credential
		{"POST", chPath + "/keys/write/regenerate", nil},
		{"POST", chPath + "/keys/read/regenerate", nil},
		{"PUT", chPath + "/device-keys", map[string]any{"deviceKeys": []string{"dev-1"}}},
		{"PATCH", chPath + "/points/1764471660000/1", map[string]any{"comment": "x"}},
		{"DELETE", chPath + "/points", nil},
		{"POST", fmt.Sprintf("/api/t1/imports/%d/commit", batch.ID), nil},
		{"DELETE", fmt.Sprintf("/api/t1/imports/%d", batch.ID), nil},
		{"PUT", chPath + "/monitors/alive", map[string]any{"minutes": 20}},
		{"DELETE", chPath + "/monitors/alive", nil},
		{"POST", chPath + "/monitors/data", rule},
		{"PATCH", chPath + "/monitors/data/1", map[string]any{"val1": 2}},
		{"DELETE", chPath + "/monitors/data/1", nil},
		{"PATCH", tPath, map[string]any{"name": "renamed"}},
		{"POST", tPath + "/test", nil},
		{"DELETE", tPath, nil},
		{"DELETE", chPath, nil},
	} {
		if r := member.do(tc.method, tc.path, tc.body, nil); r.status != http.StatusForbidden {
			t.Errorf("viewer %s %s = %d, want 403: %s", tc.method, tc.path, r.status, r.body)
		}
	}
	if r := member.upload(chPath+"/imports", "b.csv", exportCSV, "", nil); r.status != http.StatusForbidden {
		t.Errorf("viewer import upload = %d, want 403: %s", r.status, r.body)
	}
	// Reads stay.
	for _, p := range []string{chPath, chPath + "/series", chPath + "/monitors/alive", chPath + "/monitors/data",
		"/api/t1/notify-targets", tPath + "/log", fmt.Sprintf("/api/t1/imports/%d", batch.ID), chPath + "/export.csv"} {
		if r := member.do("GET", p, nil, nil); r.status != http.StatusOK {
			t.Errorf("viewer GET %s = %d, want 200: %s", p, r.status, r.body)
		}
	}
	// The device API's deletion with the viewer's user key is refused too.
	raw := rawExchange(t, strings.TrimPrefix(e.base, "http://"), "DELETE /api/v2/channels/"+itoa(ch.ID)+"/data?userKey="+key.UserKey+" HTTP/1.1\r\nHost: a\r\nConnection: close\r\n\r\n")
	if !strings.HasPrefix(raw, "HTTP/1.1 403") {
		t.Errorf("device-API deletion with a viewer's user key: %q", raw)
	}
	// Nothing changed.
	c, err := e.a.Store.Channels().Get(t.Context(), ch.ID)
	if err != nil || c.Name != "" {
		t.Fatalf("channel after the attempts: %+v %v", c, err)
	}
	if _, err := e.a.Store.Notify().Target(t.Context(), target.ID); err != nil {
		t.Fatalf("target after the attempts: %v", err)
	}
}
