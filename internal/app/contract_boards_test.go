// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// boardsOperations are the board, chart and channel management operations
// (M3 boards) with the statuses boardsContract exercises; TestContract
// checks them with the others (implemented).
var boardsOperations = map[string][]int{
	"listBoards":           {200, 400, 401},
	"createBoard":          {200, 201, 400, 401, 403, 404, 409},
	"patchBoard":           {200, 400, 401, 403, 404, 415},
	"deleteBoard":          {204, 401, 403, 404},
	"patchLayout":          {200, 400, 401, 403, 404},
	"createChart":          {201, 400, 401, 403, 404, 409},
	"getChart":             {200, 404},
	"patchChart":           {200, 400, 401, 403, 404},
	"deleteChart":          {204, 401, 403, 404},
	"deleteChannel":        {204, 401, 404},
	"regenerateChannelKey": {200, 401, 404},
	"putDeviceKeys":        {200, 400, 401, 404, 409},
	"deleteAllPoints":      {204, 401, 404},
}

// boardsContract exercises the M3 board and channel management endpoints
// through the contract-checking client of TestContract: the flows of the
// board editor and the channel settings, and a table of who may do what
// (anonymous, kiosk-link session, viewer, another member, administrator).
// admin is the instance owner of TestContract (an administrator).
func boardsContract(t *testing.T, a *App, clock *core.FakeClock, newClient func() *client, admin *client) {
	ctx := context.Background()
	hash, err := a.native.auth.HashPassword(ctx, "board password")
	if err != nil {
		t.Fatal(err)
	}
	login := func(email string, role domain.Role) (*client, int64) {
		t.Helper()
		u, err := a.Store.Users().Create(ctx, store.UserCreate{Email: email, Name: strings.Split(email, "@")[0],
			PasswordHash: hash, Role: role, State: domain.UserActive, Now: clock.Now()})
		if err != nil {
			t.Fatal(err)
		}
		c := newClient()
		c.expect("POST", "/api/t1/session", map[string]any{"email": email, "password": "board password"}, nil, 200)
		return c, u.ID
	}
	owner, ownerID := login("board-owner@example.invalid", domain.RoleMember)
	other, _ := login("board-other@example.invalid", domain.RoleMember)
	viewer, _ := login("board-viewer@example.invalid", domain.RoleViewer)
	anon := newClient()

	type idJSON struct {
		ID           int64
		DefaultBoard int64
	}
	var ch, ch2 idJSON
	fields := make([]map[string]string, 8)
	for i := range fields {
		fields[i] = map[string]string{"name": "", "color": fmt.Sprint(i + 1)}
	}
	fields[0]["name"] = "温度"
	owner.expect("POST", "/api/t1/channels", map[string]any{"name": "Room", "fields": fields}, nil, 201).json(t, &ch)
	owner.expect("POST", "/api/t1/channels", nil, nil, 201).json(t, &ch2)

	// Boards: create, read back, list, change.
	type boardJSON struct {
		ID, Channel         int64
		Name, Visibility    string
		Background          string
		ChartHeight, Charts int
		Editable            bool
		FirstTime           *bool
		OwnerName           string
	}
	var plan boardJSON
	r := owner.expect("POST", "/api/t1/boards", map[string]any{"name": "Plan", "description": "first floor"}, nil, 201)
	r.json(t, &plan)
	if plan.ID == 0 || plan.Name != "Plan" || plan.Visibility != "private" || plan.ChartHeight != 3 || !plan.Editable ||
		r.header.Get("Location") != fmt.Sprintf("/api/t1/boards/%d", plan.ID) {
		t.Fatalf("created board %+v %v", plan, r.header)
	}
	owner.expect("POST", "/api/t1/boards", map[string]any{"visibility": "world"}, invalid, 400)
	owner.expect("POST", "/api/t1/boards", map[string]any{"name": "x", "extra": 1}, invalid, 400)
	var def boardJSON
	owner.expect("POST", "/api/t1/boards", map[string]any{"channel": ch.ID}, nil, 200).json(t, &def)
	if def.ID != ch.DefaultBoard {
		t.Fatalf("default board %d, want %d", def.ID, ch.DefaultBoard)
	}
	owner.expect("DELETE", fmt.Sprintf("/api/t1/boards/%d", ch2.DefaultBoard), nil, nil, 204)
	owner.expect("POST", "/api/t1/boards", map[string]any{"channel": ch2.ID}, nil, 201).json(t, &def)
	var ch2Now idJSON
	owner.expect("GET", fmt.Sprintf("/api/t1/channels/%d", ch2.ID), nil, nil, 200).json(t, &ch2Now)
	if def.ID == ch2.DefaultBoard || ch2Now.DefaultBoard != def.ID || def.Channel != ch2.ID || def.FirstTime == nil || !*def.FirstTime {
		t.Fatalf("recreated default board %+v, channel now %+v", def, ch2Now)
	}
	owner.expect("POST", "/api/t1/boards", map[string]any{"channel": 2147483000}, nil, 404)
	patch := map[string]any{"name": "1F", "description": "plan", "visibility": "members",
		"background": "https://example.invalid/floor.png", "chartHeight": 4}
	owner.expect("PATCH", fmt.Sprintf("/api/t1/boards/%d", plan.ID), patch, nil, 200).json(t, &plan)
	if plan.Name != "1F" || plan.Visibility != "members" || plan.Background != "https://example.invalid/floor.png" || plan.ChartHeight != 4 {
		t.Fatalf("patched board %+v", plan)
	}
	owner.expect("PATCH", fmt.Sprintf("/api/t1/boards/%d", plan.ID), map[string]any{"background": "http://example.invalid/a.png"}, nil, 400)
	owner.expect("PATCH", fmt.Sprintf("/api/t1/boards/%d", plan.ID), map[string]any{"channel": ch.ID}, nil, 400)
	owner.expect("PATCH", fmt.Sprintf("/api/t1/boards/%d", plan.ID), "name=x", map[string]string{"Content-Type": "text/plain", invalidHeader: "1"}, 415)
	var mine, shared []boardJSON
	owner.expect("GET", "/api/t1/boards", nil, nil, 200).json(t, &mine)
	other.expect("GET", "/api/t1/boards?scope=members", nil, nil, 200).json(t, &shared)
	var sharedPlan *boardJSON
	for i := range shared {
		if shared[i].ID == plan.ID {
			sharedPlan = &shared[i]
		}
		if shared[i].OwnerName == "board-other" {
			t.Fatalf("own board in the members list: %+v", shared[i])
		}
	}
	if len(mine) != 3 || sharedPlan == nil || sharedPlan.Editable || sharedPlan.OwnerName != "board-owner" {
		t.Fatalf("lists: mine %+v shared %+v", mine, shared)
	}
	owner.expect("GET", "/api/t1/boards?scope=everything", nil, invalid, 400)

	// Charts: create with tolerant options, read, change, move, delete.
	type chartJSON struct {
		ID, Channel          int64
		Type, InfoType, Name string
		Left, Top, Width     int
		ChannelName          string
		Options              map[string]any
		ChannelMissing       bool
	}
	var line, gauge chartJSON
	r = owner.expect("POST", fmt.Sprintf("/api/t1/boards/%d/charts", plan.ID), map[string]any{"channel": ch.ID, "type": "line",
		"name": "温度", "options": map[string]any{"d1": 0, "n": "120", "v0Min": "", "v0Max": "40", "opacity": 0.5, "zindex": "1"}}, nil, 201)
	r.json(t, &line)
	if line.Type != "line" || line.ChannelName != "Room" || line.Options["d1"] != "0" || line.Options["n"] != 120.0 ||
		line.Options["v0Max"] != 40.0 || line.Options["opacity"] != "0.5" || line.Width != 4 ||
		r.header.Get("Location") != fmt.Sprintf("/api/t1/charts/%d", line.ID) {
		t.Fatalf("created chart %+v %v", line, r.header)
	}
	owner.expect("POST", fmt.Sprintf("/api/t1/boards/%d/charts", plan.ID), map[string]any{"channel": ch.ID, "type": "gauge",
		"options": map[string]any{"d1": "0", "GMin": 0, "GMax": 60, "RMin": "80", "RMax": "100"}}, nil, 201).json(t, &gauge)
	if gauge.Left != 4 || gauge.Top != 0 {
		t.Fatalf("second tile not in the first free area: %+v", gauge)
	}
	owner.expect("POST", fmt.Sprintf("/api/t1/boards/%d/charts", plan.ID), map[string]any{"channel": ch.ID}, nil, 400)
	owner.expect("POST", fmt.Sprintf("/api/t1/boards/%d/charts", plan.ID), map[string]any{"channel": ch.ID, "infotype": "loc"}, nil, 400)
	owner.expect("POST", fmt.Sprintf("/api/t1/boards/%d/charts", plan.ID), map[string]any{"channel": ch.ID, "width": 13}, invalid, 400)
	owner.expect("POST", "/api/t1/boards/999/charts", map[string]any{"channel": ch.ID}, nil, 404)
	var got chartJSON
	owner.expect("GET", fmt.Sprintf("/api/t1/charts/%d", line.ID), nil, nil, 200).json(t, &got)
	if got.ID != line.ID || got.Name != "温度" {
		t.Fatalf("chart %+v", got)
	}
	owner.expect("PATCH", fmt.Sprintf("/api/t1/charts/%d", line.ID), map[string]any{"type": "smooth",
		"options": map[string]any{"d2": "1", "datepick": "true"}}, nil, 200).json(t, &got)
	if got.Type != "smooth" || got.Options["d1"] != "0" || got.Options["d2"] != "1" || got.Options["datepick"] != true || got.Options["n"] != 120.0 {
		t.Fatalf("patched chart %+v", got)
	}
	owner.expect("PATCH", fmt.Sprintf("/api/t1/charts/%d", line.ID), map[string]any{"infotype": "photo"}, nil, 400)
	owner.expect("PATCH", fmt.Sprintf("/api/t1/charts/%d", line.ID), map[string]any{"options": map[string]any{"v0Min": 50}}, nil, 400)
	var moved boardJSON
	layout := map[string]any{"chartHeight": 5, "tiles": []map[string]any{{"chart": line.ID, "left": 6, "top": 5, "width": 6}}}
	owner.expect("PATCH", fmt.Sprintf("/api/t1/boards/%d/layout", plan.ID), layout, nil, 200).json(t, &moved)
	owner.expect("GET", fmt.Sprintf("/api/t1/charts/%d", line.ID), nil, nil, 200).json(t, &got)
	if moved.ChartHeight != 5 || got.Left != 6 || got.Top != 5 || got.Width != 6 {
		t.Fatalf("layout: board %+v chart %+v", moved, got)
	}
	owner.expect("PATCH", fmt.Sprintf("/api/t1/boards/%d/layout", plan.ID), map[string]any{"tiles": []map[string]any{{"chart": line.ID, "left": 8, "top": 0, "width": 6}}}, nil, 400)
	owner.expect("PATCH", fmt.Sprintf("/api/t1/boards/%d/layout", plan.ID), map[string]any{"tiles": []map[string]any{{"chart": line.ID}}}, invalid, 400)
	owner.expect("PATCH", "/api/t1/boards/999/layout", map[string]any{"chartHeight": 3}, nil, 404)

	// Quotas: 409 quota_exceeded with the limit.
	if err := a.Store.Settings().Set(ctx, config.KeyQuotaMaxCharts, "2", 0, clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := a.ReloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
	var quota struct {
		Code, Limit string
		Max         int64
	}
	owner.expect("POST", fmt.Sprintf("/api/t1/boards/%d/charts", plan.ID), map[string]any{"channel": ch.ID, "type": "list"}, nil, 409).json(t, &quota)
	if quota.Code != "quota_exceeded" || quota.Limit != "maxCharts" || quota.Max != 2 {
		t.Fatalf("chart quota %+v", quota)
	}
	if err := a.Store.Settings().Delete(ctx, config.KeyQuotaMaxCharts); err != nil {
		t.Fatal(err)
	}
	if err := a.ReloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
	maxBd := int64(2) // "Plan" and one more; default boards do not count
	if _, err := a.Store.Users().Update(ctx, ownerID, store.UserPatch{MaxBd: &maxBd}); err != nil {
		t.Fatal(err)
	}
	var spare boardJSON
	owner.expect("POST", "/api/t1/boards", nil, nil, 201).json(t, &spare)
	owner.expect("POST", "/api/t1/boards", nil, nil, 409).json(t, &quota)
	if quota.Limit != "maxBd" || quota.Max != 2 {
		t.Fatalf("board quota %+v", quota)
	}

	// Who may do what. B is private, M visible to members; the kiosk-link
	// session is bound to B.
	var cb chartJSON
	owner.expect("POST", fmt.Sprintf("/api/t1/boards/%d/charts", spare.ID), map[string]any{"channel": ch.ID,
		"options": map[string]any{"d1": "0"}}, nil, 201).json(t, &cb)
	priv, members, cm := spare.ID, plan.ID, gauge.ID
	kiosk := kioskClient(t, a, clock, newClient(), priv)
	chartBody := map[string]any{"channel": ch.ID, "options": map[string]any{"d1": "0"}}
	type row struct {
		method, path string
		body         any
		want         map[string]int // anon, kiosk, viewer, other, admin
	}
	b := func(id int64, rest string) string { return fmt.Sprintf("/api/t1/boards/%d%s", id, rest) }
	c := func(id int64, rest string) string { return fmt.Sprintf("/api/t1/charts/%d%s", id, rest) }
	chp := func(rest string) string { return fmt.Sprintf("/api/t1/channels/%d%s", ch.ID, rest) }
	writes := map[string]int{"anon": 401, "kiosk": 401}
	with := func(m map[string]int) map[string]int {
		out := map[string]int{}
		for k, v := range writes {
			out[k] = v
		}
		for k, v := range m {
			out[k] = v
		}
		return out
	}
	table := []row{
		{"GET", "/api/t1/boards", nil, with(map[string]int{"viewer": 200, "other": 200, "admin": 200})},
		{"POST", "/api/t1/boards", map[string]any{"channel": ch.ID}, with(map[string]int{"viewer": 403, "other": 404, "admin": 200})},
		{"PATCH", b(priv, ""), map[string]any{"name": "x"}, with(map[string]int{"viewer": 404, "other": 404, "admin": 200})},
		{"PATCH", b(members, ""), map[string]any{"name": "x"}, with(map[string]int{"viewer": 403, "other": 403})},
		{"PATCH", b(priv, "/layout"), map[string]any{"chartHeight": 3}, with(map[string]int{"viewer": 404, "other": 404, "admin": 200})},
		{"PATCH", b(members, "/layout"), map[string]any{"chartHeight": 3}, with(map[string]int{"viewer": 403, "other": 403})},
		{"POST", b(priv, "/charts"), chartBody, with(map[string]int{"viewer": 404, "other": 404})},
		{"POST", b(members, "/charts"), chartBody, with(map[string]int{"viewer": 403, "other": 403})},
		{"GET", c(cb.ID, ""), nil, map[string]int{"anon": 404, "kiosk": 200, "viewer": 404, "other": 404, "admin": 200}},
		{"GET", c(cm, ""), nil, map[string]int{"anon": 404, "kiosk": 404, "viewer": 200, "other": 200}},
		{"PATCH", c(cb.ID, ""), map[string]any{"name": "y"}, with(map[string]int{"viewer": 404, "other": 404, "admin": 200})},
		{"PATCH", c(cm, ""), map[string]any{"name": "y"}, with(map[string]int{"viewer": 403, "other": 403})},
		{"DELETE", c(cb.ID, ""), nil, with(map[string]int{"viewer": 404, "other": 404})},
		{"DELETE", c(cm, ""), nil, with(map[string]int{"viewer": 403, "other": 403})},
		{"DELETE", b(priv, ""), nil, with(map[string]int{"viewer": 404, "other": 404})},
		{"DELETE", b(members, ""), nil, with(map[string]int{"viewer": 403, "other": 403})},
		{"DELETE", chp(""), nil, with(map[string]int{"viewer": 404, "other": 404})},
		{"POST", chp("/keys/write/regenerate"), nil, with(map[string]int{"viewer": 404, "other": 404})},
		{"PUT", chp("/device-keys"), map[string]any{"deviceKeys": []string{}}, with(map[string]int{"viewer": 404, "other": 404, "admin": 200})},
		{"DELETE", chp("/points"), nil, with(map[string]int{"viewer": 404, "other": 404})},
	}
	actors := map[string]*client{"anon": anon, "kiosk": kiosk, "viewer": viewer, "other": other, "admin": admin}
	for _, tt := range table {
		for _, name := range []string{"anon", "kiosk", "viewer", "other", "admin"} {
			want, ok := tt.want[name]
			if !ok {
				continue
			}
			if r := actors[name].do(tt.method, tt.path, tt.body, nil); r.status != want {
				t.Errorf("%s %s as %s = %d, want %d: %s", tt.method, tt.path, name, r.status, want, r.body)
			}
		}
	}
	admin.expect("DELETE", c(cm, ""), nil, nil, 204)
	admin.expect("DELETE", b(members, ""), nil, nil, 204)
	owner.expect("DELETE", c(cb.ID, ""), nil, nil, 204)
	owner.expect("DELETE", c(cb.ID, ""), nil, nil, 404)

	// Device keys: at most four, unique per user (409 across channels).
	var dk struct{ DeviceKeys []string }
	owner.expect("PUT", chp("/device-keys"), map[string]any{"deviceKeys": []string{"node-a", "ノードB"}}, nil, 200).json(t, &dk)
	if strings.Join(dk.DeviceKeys, ",") != "node-a,ノードB" {
		t.Fatalf("device keys %v", dk.DeviceKeys)
	}
	owner.expect("PUT", chp("/device-keys"), map[string]any{"deviceKeys": []string{"a", "b", "c", "d", "e"}}, invalid, 400)
	owner.expect("PUT", chp("/device-keys"), map[string]any{"deviceKeys": []string{"x", "x"}}, nil, 400)
	owner.expect("PUT", fmt.Sprintf("/api/t1/channels/%d/device-keys", ch2.ID), map[string]any{"deviceKeys": []string{"node-a"}}, nil, 409)
	owner.expect("PUT", "/api/t1/channels/999/device-keys", map[string]any{"deviceKeys": []string{}}, nil, 404)

	// Key regeneration: the old write key stops working at once.
	var keys, fresh struct{ ReadKey, WriteKey string }
	owner.expect("GET", chp("/keys"), nil, nil, 200).json(t, &keys)
	owner.expect("POST", chp("/keys/write/regenerate"), nil, nil, 200).json(t, &fresh)
	if fresh.WriteKey == keys.WriteKey || fresh.ReadKey != keys.ReadKey || len(fresh.WriteKey) != 16 {
		t.Fatal("write key not replaced")
	}
	ingest := func(key string) int {
		t.Helper()
		resp, err := http.Post(fmt.Sprintf("%s/api/v2/channels/%d/data", owner.base, ch.ID), "application/json",
			strings.NewReader(`{"writeKey":"`+key+`","d1":20}`))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if s := ingest(keys.WriteKey); s != http.StatusForbidden {
		t.Fatalf("old write key: %d", s)
	}
	if s := ingest(fresh.WriteKey); s != http.StatusOK {
		t.Fatalf("new write key: %d", s)
	}
	owner.expect("POST", chp("/keys/read/regenerate"), nil, nil, 200).json(t, &fresh)
	if fresh.ReadKey == keys.ReadKey {
		t.Fatal("read key not replaced")
	}
	owner.expect("POST", chp("/keys/user/regenerate"), nil, map[string]string{invalidHeader: "1"}, 404)
	owner.expect("POST", "/api/t1/channels/999/keys/write/regenerate", nil, nil, 404)

	// Delete all data, then the channel; its charts stay without a channel.
	owner.expect("GET", fmt.Sprintf("/api/t1/boards/%d/charts", ch.DefaultBoard), nil, nil, 200)
	owner.expect("DELETE", chp("/points"), nil, nil, 204)
	if n, _ := a.Store.Points().Count(ctx, ch.ID); n != 0 {
		t.Fatalf("%d points after deleting all data", n)
	}
	owner.expect("DELETE", "/api/t1/channels/999/points", nil, nil, 404)
	owner.expect("DELETE", chp(""), nil, nil, 204)
	owner.expect("DELETE", chp(""), nil, nil, 404)
	var left []chartJSON
	owner.expect("GET", b(def.ID, "/charts"), nil, nil, 200)
	owner.expect("GET", fmt.Sprintf("/api/t1/boards/%d/charts", ch.DefaultBoard), nil, nil, 200).json(t, &left)
	if len(left) != 1 || !left[0].ChannelMissing || left[0].ChannelName != "" {
		t.Fatalf("charts of the deleted channel: %+v", left)
	}
	owner.expect("DELETE", b(999, ""), nil, nil, 404)
}

// kioskClient returns a client with a kiosk-link session bound to board:
// a kiosk link is stored and exchanged like POST /kiosk/{token}/session
// does (a kiosk session without a live link is ended by Resolve).
func kioskClient(t *testing.T, a *App, clock *core.FakeClock, c *client, board int64) *client {
	t.Helper()
	link, hash := auth.NewKioskToken()
	now := clock.Now().UTC().Truncate(time.Millisecond)
	if _, err := a.Store.Boards().CreateKioskLink(context.Background(), domain.KioskLink{TokenHash: hash, BoardID: board,
		Label: "test", Created: now}); err != nil {
		t.Fatal(err)
	}
	token, _, err := a.native.auth.ExchangeKioskToken(context.Background(), link, "192.0.2.10")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(c.base)
	if err != nil {
		t.Fatal(err)
	}
	c.hc.Jar.SetCookies(u, []*http.Cookie{{Name: "tomoshibi_session", Value: token, Path: "/"}})
	return c
}
