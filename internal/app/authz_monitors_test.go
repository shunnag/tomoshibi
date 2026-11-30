// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"fmt"
	"strings"
	"testing"
)

// TestMonitorsAuthorization checks every endpoint of monitoring,
// notifications, sharing and kiosks for every kind of caller: anonymous,
// a kiosk session of the owner's board, a viewer, another member, an
// administrator and the owner. Callers run in that order, so the owner
// (and, where listed, the administrator) changes a resource only after
// everyone else was refused.
func TestMonitorsAuthorization(t *testing.T) {
	f := newMonitorsFixture(t)
	ch, board, _ := f.channel(f.owner)
	_, otherBoard, _ := f.channel(f.other)
	chPath := fmt.Sprintf("/api/t1/channels/%d", ch)
	bPath := fmt.Sprintf("/api/t1/boards/%d", board)
	var target struct{ ID int64 }
	f.owner.expect("POST", "/api/t1/notify-targets", map[string]any{"name": "t", "service": "slack", "param": "https://hooks.example.invalid/x"}, nil, 201).json(t, &target)
	tPath := fmt.Sprintf("/api/t1/notify-targets/%d", target.ID)
	rule := map[string]any{"field": "d1", "num": 1, "calc": "max", "eval": "ge", "val1": 1}
	f.owner.expect("POST", chPath+"/monitors/data", rule, nil, 201)
	f.owner.expect("POST", chPath+"/monitors/data", rule, nil, 201)
	f.owner.expect("PUT", chPath+"/monitors/alive", map[string]any{"minutes": 10}, nil, 200)
	var link, spare struct {
		Link struct{ ID int64 }
		URL  string
	}
	f.owner.expect("POST", bPath+"/kiosk-links", nil, nil, 201).json(t, &link)
	f.owner.expect("POST", bPath+"/kiosk-links", nil, nil, 201).json(t, &spare)
	kiosk := f.client()
	kiosk.expect("POST", "/api/t1/kiosk/"+strings.TrimPrefix(link.URL, "/k/")+"/session", nil, nil, 200)

	callers := []struct {
		name string
		c    *client
	}{{"anon", f.anon}, {"kiosk", kiosk}, {"viewer", f.viewer}, {"other", f.other}, {"admin", f.admin}, {"owner", f.owner}}
	refused := map[string]int{"anon": 401, "kiosk": 401, "viewer": 404, "other": 404}
	with := func(extra map[string]int) map[string]int {
		out := map[string]int{}
		for k, v := range refused {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	for _, tc := range []struct {
		method, path string
		body         any
		want         map[string]int // callers left out are not tried
	}{
		{"GET", "/api/t1/monitors", nil, map[string]int{"anon": 401, "kiosk": 401, "viewer": 200, "other": 200, "admin": 200, "owner": 200}},
		{"GET", chPath + "/monitors/alive", nil, with(map[string]int{"admin": 200, "owner": 200})},
		{"PUT", chPath + "/monitors/alive", map[string]any{"minutes": 30}, with(map[string]int{"admin": 200, "owner": 200})},
		{"GET", chPath + "/monitors/data", nil, with(map[string]int{"admin": 200, "owner": 200})},
		{"POST", chPath + "/monitors/data", rule, with(map[string]int{"admin": 201, "owner": 201})},
		{"PATCH", chPath + "/monitors/data/0", map[string]any{"val1": 2}, with(map[string]int{"admin": 200, "owner": 200})},
		{"DELETE", chPath + "/monitors/data/1", nil, with(map[string]int{"owner": 204})},
		{"DELETE", chPath + "/monitors/data/0", nil, with(map[string]int{"admin": 204})},
		{"DELETE", chPath + "/monitors/alive", nil, with(map[string]int{"owner": 204})},
		{"GET", "/api/t1/notify-targets", nil, map[string]int{"anon": 401, "kiosk": 401, "viewer": 200, "other": 200, "admin": 200, "owner": 200}},
		{"POST", "/api/t1/notify-targets", map[string]any{"service": "slack", "param": "https://hooks.example.invalid/y"},
			map[string]int{"anon": 401, "kiosk": 401, "viewer": 403, "other": 201, "admin": 201, "owner": 201}},
		{"PATCH", tPath, map[string]any{"name": "renamed"}, with(map[string]int{"admin": 200, "owner": 200})},
		{"GET", tPath + "/log", nil, with(map[string]int{"admin": 200, "owner": 200})},
		{"POST", tPath + "/test", nil, with(map[string]int{"owner": 200})},
		{"DELETE", tPath, nil, with(map[string]int{"owner": 204})},
		{"GET", bPath + "/share", nil, with(map[string]int{"admin": 200, "owner": 200})},
		{"PUT", bPath + "/share", map[string]any{"visibility": "members"}, with(map[string]int{"admin": 200, "owner": 200})},
		{"GET", bPath + "/kiosk-links", nil, map[string]int{"anon": 401, "kiosk": 401, "viewer": 403, "other": 403, "admin": 200, "owner": 200}},
		{"POST", bPath + "/kiosk-links", nil, map[string]int{"anon": 401, "kiosk": 401, "viewer": 403, "other": 403, "admin": 201, "owner": 201}},
		{"DELETE", fmt.Sprintf("/api/t1/kiosk-links/%d", spare.Link.ID), nil, with(map[string]int{"owner": 204})},
		{"GET", "/api/t1/gallery", nil, map[string]int{"anon": 403, "kiosk": 403, "viewer": 403, "admin": 403}},
		// A kiosk session reads its own board only, and reads nothing else.
		{"GET", bPath, nil, map[string]int{"anon": 404, "kiosk": 200, "other": 200, "owner": 200}},
		{"GET", fmt.Sprintf("/api/t1/boards/%d", otherBoard), nil, map[string]int{"kiosk": 404}},
		{"GET", "/api/t1/channels", nil, map[string]int{"kiosk": 401}},
	} {
		for _, c := range callers {
			want, ok := tc.want[c.name]
			if !ok {
				continue
			}
			if r := c.c.do(tc.method, tc.path, tc.body, nil); r.status != want {
				t.Errorf("%s %s as %s = %d, want %d: %s", tc.method, tc.path, c.name, r.status, want, r.body)
			}
		}
	}
	// CSRF rules of httpx apply: no header, or a foreign origin, is refused.
	f.owner.expect("PUT", chPath+"/monitors/alive", map[string]any{"minutes": 30}, map[string]string{"X-Tomoshibi-Request": ""}, 403)
	f.owner.expect("POST", "/api/t1/notify-targets", map[string]any{"service": "slack", "param": "https://hooks.example.invalid/z"},
		map[string]string{"Origin": "https://evil.example.invalid"}, 403)
	f.anon.expect("POST", "/api/t1/kiosk/"+strings.TrimPrefix(spare.URL, "/k/")+"/session", nil, map[string]string{"X-Tomoshibi-Request": ""}, 403)
}
