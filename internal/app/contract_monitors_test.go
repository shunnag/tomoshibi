// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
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
	"github.com/shunnag/tomoshibi/internal/store"
)

// implementedMonitors lists the operations of monitoring, notifications,
// sharing and kiosks with the statuses TestContractMonitors must have
// seen (and validated against api/openapi.yaml).
var implementedMonitors = map[string][]int{
	"listMonitors":       {200, 401},
	"getAliveMonitor":    {200, 401, 404},
	"putAliveMonitor":    {200, 400, 401, 404},
	"deleteAliveMonitor": {204, 401, 404},
	"listDataMonitors":   {200, 401, 404},
	"createDataMonitor":  {201, 400, 401, 404},
	"patchDataMonitor":   {200, 400, 401, 404},
	"deleteDataMonitor":  {204, 401, 404},
	"listNotifyTargets":  {200, 401},
	"createNotifyTarget": {201, 400, 401, 403, 409},
	"patchNotifyTarget":  {200, 400, 401, 404},
	"deleteNotifyTarget": {204, 401, 404},
	"testNotifyTarget":   {200, 401, 404, 429},
	"getNotifyLog":       {200, 401, 404},
	"getBoardShare":      {200, 401, 403, 404},
	"putBoardShare":      {200, 400, 401, 403, 404},
	"getGallery":         {200, 400, 403},
	"listKioskLinks":     {200, 401, 403, 404},
	"createKioskLink":    {201, 400, 401, 403, 404},
	"revokeKioskLink":    {204, 401, 404},
	"exchangeKioskLink":  {200, 404, 429}, // 403 (CSRF guard): TestMonitorsAuthorization
}

// receiver is a mock webhook endpoint that records the bodies it gets.
type receiver struct {
	mu     sync.Mutex
	bodies []string
	status int
}

func (rv *receiver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	rv.mu.Lock()
	rv.bodies = append(rv.bodies, string(b))
	status := rv.status
	rv.mu.Unlock()
	if status == 0 {
		status = 200
	}
	w.WriteHeader(status)
}

func (rv *receiver) got() []string {
	rv.mu.Lock()
	defer rv.mu.Unlock()
	return append([]string(nil), rv.bodies...)
}

// monitorsFixture is an instance with an owner, another member, a viewer
// and an administrator, each logged in with their own client.
type monitorsFixture struct {
	t                                 *testing.T
	a                                 *App
	clock                             *core.FakeClock
	srv                               *httptest.Server
	ct                                *contract
	owner, other, viewer, admin, anon *client
	ids                               map[string]int64
}

func newMonitorsFixture(t *testing.T) *monitorsFixture {
	t.Helper()
	t.Setenv(LoopbackTargetsEnv, "1") // the mock receiver listens on 127.0.0.1
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	clock := core.NewFakeClock(time.Date(2026, 11, 30, 3, 0, 0, 0, time.UTC))
	a, err := New(t.Context(), Options{DataDir: t.TempDir(), Clock: clock, Logger: quiet, Version: "test",
		PasswordParams: auth.Params{MemoryKiB: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)
	doc, err := openapi3.NewLoader().LoadFromData(apispec.OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	doc.Servers = openapi3.Servers{{URL: srv.URL + "/api/t1"}}
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}
	f := &monitorsFixture{t: t, a: a, clock: clock, srv: srv, ids: map[string]int64{},
		ct: &contract{t: t, router: router, base: http.DefaultTransport, seen: map[string]map[int]bool{}}}
	ctx := context.Background()
	hash, err := a.native.auth.HashPassword(ctx, "a long password")
	if err != nil {
		t.Fatal(err)
	}
	login := func(name string, role domain.Role) *client {
		u, err := a.Store.Users().Create(ctx, store.UserCreate{Email: name + "@example.invalid", Name: name, PasswordHash: hash,
			Role: role, State: domain.UserActive, Locale: "en", Now: clock.Now()})
		if err != nil {
			t.Fatal(err)
		}
		f.ids[name] = u.ID
		c := f.client()
		c.expect("POST", "/api/t1/session", map[string]any{"email": name + "@example.invalid", "password": "a long password"}, nil, 200)
		return c
	}
	f.admin = login("admin", domain.RoleAdmin)
	f.owner = login("owner", domain.RoleMember)
	f.other = login("other", domain.RoleMember)
	f.viewer = login("viewer", domain.RoleViewer)
	f.anon = f.client()
	return f
}

func (f *monitorsFixture) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: f.t, base: f.srv.URL, hc: &http.Client{Transport: f.ct, Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// channel creates a channel of c and returns its id, default board and
// write key.
func (f *monitorsFixture) channel(c *client) (ch, board int64, writeKey string) {
	var created struct{ ID, DefaultBoard int64 }
	c.expect("POST", "/api/t1/channels", map[string]any{"name": "Greenhouse"}, nil, 201).json(f.t, &created)
	var keys struct{ WriteKey, ReadKey string }
	c.expect("GET", fmt.Sprintf("/api/t1/channels/%d/keys", created.ID), nil, nil, 200).json(f.t, &keys)
	return created.ID, created.DefaultBoard, keys.WriteKey
}

// post sends one data point to the device API.
func (f *monitorsFixture) post(ch int64, writeKey, body string) {
	f.t.Helper()
	f.clock.Advance(time.Second)
	b := strings.Replace(body, "{", `{"writeKey":"`+writeKey+`",`, 1)
	resp, err := http.Post(fmt.Sprintf("%s/api/v2/channels/%d/data", f.srv.URL, ch), "application/json", strings.NewReader(b))
	if err != nil || resp.StatusCode != 200 {
		f.t.Fatalf("ingest: %v %v", resp, err)
	}
	_ = resp.Body.Close()
}

// deliver runs the outbox once after the first-attempt delay.
func (f *monitorsFixture) deliver() {
	f.clock.Advance(11 * time.Second)
	f.a.mon.worker.RunOnce(context.Background())
}

func (f *monitorsFixture) checkCovered(ops map[string][]int) {
	var missing []string
	for op, statuses := range ops {
		for _, s := range statuses {
			if !f.ct.seen[op][s] {
				missing = append(missing, fmt.Sprintf("%s %d", op, s))
			}
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		f.t.Errorf("not exercised: %s", strings.Join(missing, ", "))
	}
}

func TestContractMonitors(t *testing.T) {
	f := newMonitorsFixture(t)
	rv := &receiver{}
	hook := httptest.NewServer(rv)
	defer hook.Close()
	ch, board, writeKey := f.channel(f.owner)
	otherCh, _, _ := f.channel(f.other)
	chPath := fmt.Sprintf("/api/t1/channels/%d", ch)

	// Notification targets.
	f.anon.expect("GET", "/api/t1/notify-targets", nil, nil, 401)
	f.anon.expect("POST", "/api/t1/notify-targets", map[string]any{"service": "webhook", "param": hook.URL}, nil, 401)
	f.viewer.expect("POST", "/api/t1/notify-targets", map[string]any{"service": "webhook", "param": hook.URL}, nil, 403)
	if r := f.owner.expect("POST", "/api/t1/notify-targets", map[string]any{"service": "webhook", "param": "ftp://example.invalid/x"}, nil, 400); !strings.Contains(string(r.body), "param") {
		t.Fatalf("bad URL: %s", r.body)
	}
	f.owner.expect("POST", "/api/t1/notify-targets", map[string]any{"service": "webhook", "param": "http://169.254.169.254/latest"}, nil, 400)
	var target struct {
		ID          int64
		Name        string
		ParamMasked string
		Usable      bool
		Preset      string
	}
	r := f.owner.expect("POST", "/api/t1/notify-targets", map[string]any{"name": "hook", "service": "webhook", "param": hook.URL + "/secretpath"}, nil, 201)
	r.json(t, &target)
	if !target.Usable || target.Preset != "generic" || strings.Contains(string(r.body), "secretpath") || !strings.HasPrefix(target.ParamMasked, hook.URL) {
		t.Fatalf("created target %s", r.body)
	}
	tPath := fmt.Sprintf("/api/t1/notify-targets/%d", target.ID)
	f.owner.expect("POST", "/api/t1/notify-targets", map[string]any{"name": "hook", "service": "slack", "param": hook.URL}, nil, 400) // duplicate name
	var list []map[string]any
	f.owner.expect("GET", "/api/t1/notify-targets", nil, nil, 200).json(t, &list)
	if len(list) != 1 {
		t.Fatalf("targets %v", list)
	}
	f.other.expect("GET", "/api/t1/notify-targets", nil, nil, 200).json(t, &list)
	if len(list) != 0 {
		t.Fatalf("other's targets %v", list)
	}
	f.owner.expect("PATCH", tPath, map[string]any{"name": "My hook"}, nil, 200).json(t, &target)
	if target.Name != "My hook" {
		t.Fatalf("renamed %+v", target)
	}
	f.owner.expect("PATCH", tPath, map[string]any{"param": "not a URL"}, nil, 400)
	f.other.expect("PATCH", tPath, map[string]any{"name": "x"}, nil, 404)
	f.anon.expect("PATCH", tPath, map[string]any{"name": "x"}, nil, 401)
	var result struct {
		OK     bool
		Status int
		Detail string
	}
	f.owner.expect("POST", tPath+"/test", nil, nil, 200).json(t, &result)
	if !result.OK || result.Status != 200 || len(rv.got()) != 1 || !strings.Contains(rv.got()[0], "Test notification") {
		t.Fatalf("test delivery %+v %v", result, rv.got())
	}
	if r := f.owner.expect("POST", tPath+"/test", nil, nil, 429); r.header.Get("Retry-After") == "" {
		t.Fatal("429 without Retry-After")
	}
	f.other.expect("POST", tPath+"/test", nil, nil, 404)
	f.anon.expect("POST", tPath+"/test", nil, nil, 401)
	var log []struct {
		Kind, State string
		Attempts    int
	}
	f.owner.expect("GET", tPath+"/log", nil, nil, 200).json(t, &log)
	if len(log) != 1 || log[0].Kind != "test" || log[0].State != "sent" || log[0].Attempts != 1 {
		t.Fatalf("log %+v", log)
	}
	f.other.expect("GET", tPath+"/log", nil, nil, 404)
	f.anon.expect("GET", tPath+"/log", nil, nil, 401)
	// Quota (quota.max_ntf or the user's override).
	one := int64(1)
	if _, err := f.a.Store.Users().Update(t.Context(), f.ids["owner"], store.UserPatch{MaxNtf: &one}); err != nil {
		t.Fatal(err)
	}
	if r := f.owner.expect("POST", "/api/t1/notify-targets", map[string]any{"service": "slack", "param": hook.URL}, nil, 409); r.code(t) != "quota_exceeded" {
		t.Fatalf("quota: %s", r.body)
	}

	// Receive monitor.
	f.anon.expect("GET", "/api/t1/monitors", nil, nil, 401)
	f.owner.expect("GET", chPath+"/monitors/alive", nil, nil, 404)
	f.owner.expect("PUT", chPath+"/monitors/alive", map[string]any{"minutes": "0"}, invalid, 400)
	f.owner.expect("PUT", chPath+"/monitors/alive", map[string]any{"minutes": 30, "notify": 999}, nil, 400)
	f.other.expect("PUT", chPath+"/monitors/alive", map[string]any{"minutes": 30}, nil, 404)
	f.anon.expect("PUT", chPath+"/monitors/alive", map[string]any{"minutes": 30}, nil, 401)
	var alive struct {
		Channel  int64
		Minutes  int
		Notify   *int64
		Active   bool
		Notified bool
		LastPost *string
	}
	f.owner.expect("PUT", chPath+"/monitors/alive", map[string]any{"minutes": "1", "notify": fmt.Sprint(target.ID), "active": "true"}, nil, 200).json(t, &alive)
	if alive.Minutes != 1 || alive.Notify == nil || *alive.Notify != target.ID || !alive.Active || alive.Notified || alive.LastPost != nil {
		t.Fatalf("alive %+v", alive)
	}
	f.owner.expect("GET", chPath+"/monitors/alive", nil, nil, 200)
	f.other.expect("GET", chPath+"/monitors/alive", nil, nil, 404)
	f.anon.expect("GET", chPath+"/monitors/alive", nil, nil, 401)

	// Nothing arrives for the interval: exactly one notification.
	ctx := context.Background()
	f.clock.Advance(61 * time.Second)
	f.a.mon.runner.Tick(ctx)
	f.a.mon.runner.Tick(ctx)
	f.owner.expect("GET", chPath+"/monitors/alive", nil, nil, 200).json(t, &alive)
	if !alive.Notified {
		t.Fatalf("alive after the interval %+v", alive)
	}
	f.deliver()
	if got := rv.got(); len(got) != 2 || !strings.Contains(got[1], "has received no data for 1 minutes") {
		t.Fatalf("alive delivery %v", got)
	}
	f.clock.Advance(5 * time.Minute)
	f.a.mon.runner.Tick(ctx)
	f.deliver()
	if got := rv.got(); len(got) != 2 {
		t.Fatalf("second alive notification %v", got)
	}
	// Data re-arms it.
	f.post(ch, writeKey, `{"d1":20}`)
	f.owner.expect("GET", chPath+"/monitors/alive", nil, nil, 200).json(t, &alive)
	if alive.Notified || alive.LastPost == nil {
		t.Fatalf("alive after data %+v", alive)
	}

	// Data monitor: average of the newest 2 d1 values above 25.
	f.owner.expect("GET", chPath+"/monitors/data", nil, nil, 200)
	f.other.expect("GET", chPath+"/monitors/data", nil, nil, 404)
	f.anon.expect("GET", chPath+"/monitors/data", nil, nil, 401)
	bad := map[string]any{"field": "d1", "num": 2, "calc": "avg", "eval": "in", "val1": 5, "val2": 1}
	if r := f.owner.expect("POST", chPath+"/monitors/data", bad, nil, 400); !strings.Contains(string(r.body), "val2") {
		t.Fatalf("range: %s", r.body)
	}
	rule := map[string]any{"field": "d1", "num": "2", "calc": "average", "eval": "gt", "val1": "25", "notify": fmt.Sprint(target.ID), "active": true}
	f.other.expect("POST", chPath+"/monitors/data", rule, nil, 404)
	f.anon.expect("POST", chPath+"/monitors/data", rule, nil, 401)
	var dm struct {
		Index    int
		Field    string
		Num      int
		Calc     string
		Val1     float64
		Val2     float64
		Notify   *int64
		Active   bool
		Notified bool
	}
	f.owner.expect("POST", chPath+"/monitors/data", rule, nil, 201).json(t, &dm)
	if dm.Index != 0 || dm.Num != 2 || dm.Calc != "avg" || dm.Val1 != 25 || dm.Val2 != 0 || !dm.Active || dm.Notify == nil {
		t.Fatalf("rule %+v", dm)
	}
	f.post(ch, writeKey, `{"d1":40}`) // average of 20 and 40 = 30 > 25
	f.owner.expect("GET", chPath+"/monitors/data", nil, nil, 200)
	var rules []struct{ Notified bool }
	f.owner.expect("GET", chPath+"/monitors/data", nil, nil, 200).json(t, &rules)
	if len(rules) != 1 || !rules[0].Notified {
		t.Fatalf("rules after the threshold %+v", rules)
	}
	f.post(ch, writeKey, `{"d1":45}`) // still above: no second notification
	f.deliver()
	f.deliver()
	if got := rv.got(); len(got) != 3 || !strings.Contains(got[2], "average of d1 is 30") {
		t.Fatalf("data delivery %v", got)
	}
	f.post(ch, writeKey, `{"d1":1}`)
	f.post(ch, writeKey, `{"d1":1}`) // below: the latch clears
	f.owner.expect("GET", chPath+"/monitors/data", nil, nil, 200).json(t, &rules)
	if rules[0].Notified {
		t.Fatalf("rules after clearing %+v", rules)
	}
	f.owner.expect("PATCH", chPath+"/monitors/data/0", map[string]any{"val1": "abc"}, invalid, 400)
	f.owner.expect("PATCH", chPath+"/monitors/data/0", map[string]any{"eval": "lt", "val1": 0.5}, nil, 200).json(t, &dm)
	if dm.Val1 != 0.5 || !dm.Active {
		t.Fatalf("patched rule %+v", dm)
	}
	f.owner.expect("PATCH", chPath+"/monitors/data/5", map[string]any{"val1": 1}, nil, 404)
	f.anon.expect("PATCH", chPath+"/monitors/data/0", map[string]any{"val1": 1}, nil, 401)
	var overview []struct {
		Channel int64
		Alive   *struct{ Minutes int }
		Data    []struct{ Field string }
		Fields  []domain.Field
	}
	f.owner.expect("GET", "/api/t1/monitors", nil, nil, 200).json(t, &overview)
	if len(overview) != 1 || overview[0].Channel != ch || overview[0].Alive == nil || len(overview[0].Data) != 1 || len(overview[0].Fields) != 8 {
		t.Fatalf("overview %+v", overview)
	}
	f.other.expect("DELETE", chPath+"/monitors/data/0", nil, nil, 404)
	f.anon.expect("DELETE", chPath+"/monitors/data/0", nil, nil, 401)
	f.owner.expect("DELETE", chPath+"/monitors/data/0", nil, nil, 204)
	f.owner.expect("DELETE", chPath+"/monitors/data/0", nil, nil, 404)
	f.other.expect("DELETE", chPath+"/monitors/alive", nil, nil, 404)
	f.anon.expect("DELETE", chPath+"/monitors/alive", nil, nil, 401)
	f.owner.expect("DELETE", chPath+"/monitors/alive", nil, nil, 204)
	f.owner.expect("DELETE", chPath+"/monitors/alive", nil, nil, 404)
	f.owner.expect("GET", fmt.Sprintf("/api/t1/channels/%d/monitors/data", otherCh), nil, nil, 404)

	// Deleting a target leaves monitors without one.
	f.other.expect("DELETE", tPath, nil, nil, 404)
	f.anon.expect("DELETE", tPath, nil, nil, 401)
	f.owner.expect("DELETE", tPath, nil, nil, 204)
	f.owner.expect("DELETE", tPath, nil, nil, 404)

	// Sharing: publishing issues a view token that reads the channel on
	// /api/v2 in place of its read key; unpublishing revokes it.
	bPath := fmt.Sprintf("/api/t1/boards/%d", board)
	f.anon.expect("GET", bPath+"/share", nil, nil, 401)
	f.other.expect("GET", bPath+"/share", nil, nil, 404)
	f.owner.expect("PUT", bPath+"/share", map[string]any{"visibility": "secret"}, invalid, 400)
	f.other.expect("PUT", bPath+"/share", map[string]any{"visibility": "public"}, nil, 404)
	f.anon.expect("PUT", bPath+"/share", map[string]any{"visibility": "public"}, nil, 401)
	var share struct {
		Visibility        string
		ViewToken         *string
		Anonymous, Listed bool
	}
	f.owner.expect("GET", bPath+"/share", nil, nil, 200).json(t, &share)
	if share.Visibility != "private" || share.ViewToken != nil || share.Anonymous {
		t.Fatalf("private share %+v", share)
	}
	f.anon.expect("GET", bPath, nil, nil, 404)
	f.owner.expect("PUT", bPath+"/share", map[string]any{"visibility": "public"}, nil, 200).json(t, &share)
	if share.ViewToken == nil || !share.Anonymous || share.Listed {
		t.Fatalf("public share %+v", share)
	}
	token := *share.ViewToken
	f.other.expect("GET", bPath+"/share", nil, nil, 403) // readable now, still not theirs
	f.other.expect("PUT", bPath+"/share", map[string]any{"visibility": "private"}, nil, 403)
	f.anon.expect("GET", bPath, nil, nil, 200)
	read := func(key string) int {
		resp, err := http.Get(fmt.Sprintf("%s/api/v2/channels/%d/data?readKey=%s&n=1", f.srv.URL, ch, key))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if s := read(token); s != 200 {
		t.Fatalf("view-token read %d", s)
	}
	charts := string(f.anon.expect("GET", bPath+"/charts", nil, nil, 200).body)
	if strings.Contains(charts, writeKey) {
		t.Fatal("public chart list leaks a key")
	}

	// The gallery (off by default).
	f.anon.expect("GET", "/api/t1/gallery", nil, nil, 403)
	if err := f.a.Store.Settings().Set(ctx, "public.gallery", "true", 0, f.clock.Now()); err != nil {
		t.Fatal(err)
	}
	if err := f.a.ReloadSettings(ctx); err != nil {
		t.Fatal(err)
	}
	var gallery struct {
		Page, PerPage int
		Total         int64
		Boards        []struct {
			ID        int64
			OwnerName string
		}
	}
	f.anon.expect("GET", "/api/t1/gallery?page=1", nil, nil, 200).json(t, &gallery)
	if gallery.Total != 1 || gallery.PerPage != 16 || len(gallery.Boards) != 1 || gallery.Boards[0].ID != board || gallery.Boards[0].OwnerName != "owner" {
		t.Fatalf("gallery %+v", gallery)
	}
	f.anon.expect("GET", "/api/t1/gallery?page=0", nil, invalid, 400)
	f.owner.expect("GET", bPath+"/share", nil, nil, 200).json(t, &share)
	if !share.Listed {
		t.Fatalf("listed %+v", share)
	}
	f.owner.expect("PUT", bPath+"/share", map[string]any{"visibility": "private"}, nil, 200).json(t, &share)
	if share.ViewToken != nil {
		t.Fatalf("unpublished %+v", share)
	}
	if s := read(token); s != 403 {
		t.Fatalf("revoked view-token read %d", s)
	}
	f.owner.expect("PUT", bPath+"/share", map[string]any{"visibility": "public"}, nil, 200).json(t, &share)
	if share.ViewToken == nil || *share.ViewToken == token {
		t.Fatalf("republished with the old token %+v", share)
	}

	// Kiosk links: a view-only session bound to one board, ended by revoking.
	f.anon.expect("GET", bPath+"/kiosk-links", nil, nil, 401)
	f.other.expect("GET", bPath+"/kiosk-links", nil, nil, 403) // the board is public again
	f.other.expect("POST", bPath+"/kiosk-links", map[string]any{"label": "x"}, nil, 403)
	f.anon.expect("POST", bPath+"/kiosk-links", map[string]any{"label": "x"}, nil, 401)
	f.owner.expect("GET", "/api/t1/boards/999999/kiosk-links", nil, nil, 404)
	f.owner.expect("POST", "/api/t1/boards/999999/kiosk-links", nil, nil, 404)
	f.owner.expect("POST", bPath+"/kiosk-links", map[string]any{"label": strings.Repeat("x", 81)}, invalid, 400)
	var created struct {
		Link struct {
			ID      int64
			Board   int64
			Label   string
			Revoked *string
		}
		URL string
	}
	f.owner.expect("POST", bPath+"/kiosk-links", map[string]any{"label": "Lobby"}, nil, 201).json(t, &created)
	if created.Link.Board != board || created.Link.Label != "Lobby" || !strings.HasPrefix(created.URL, "/k/") || len(created.URL) != 3+32 {
		t.Fatalf("kiosk link %+v", created)
	}
	kioskToken := strings.TrimPrefix(created.URL, "/k/")
	var links []map[string]any
	f.owner.expect("GET", bPath+"/kiosk-links", nil, nil, 200).json(t, &links)
	if len(links) != 1 || strings.Contains(fmt.Sprint(links), kioskToken) {
		t.Fatalf("links %v", links)
	}
	f.owner.expect("PUT", bPath+"/share", map[string]any{"visibility": "private"}, nil, 200)
	kiosk := f.client()
	var ks struct {
		Kind  string
		Board int64
		User  any
	}
	kiosk.expect("POST", "/api/t1/kiosk/"+kioskToken+"/session", nil, nil, 200).json(t, &ks)
	if ks.Kind != "kiosk_link" || ks.Board != board || ks.User != nil {
		t.Fatalf("kiosk session %+v", ks)
	}
	kiosk.expect("GET", bPath, nil, nil, 200)
	kiosk.expect("GET", "/api/t1/channels", nil, nil, 401)
	kiosk.expect("GET", "/api/t1/notify-targets", nil, nil, 401)
	kiosk.expect("GET", bPath+"/share", nil, nil, 401)
	f.anon.expect("POST", "/api/t1/kiosk/"+strings.Repeat("0", 32)+"/session", nil, nil, 404)
	f.other.expect("DELETE", fmt.Sprintf("/api/t1/kiosk-links/%d", created.Link.ID), nil, nil, 404)
	f.anon.expect("DELETE", fmt.Sprintf("/api/t1/kiosk-links/%d", created.Link.ID), nil, nil, 401)
	f.owner.expect("DELETE", fmt.Sprintf("/api/t1/kiosk-links/%d", created.Link.ID), nil, nil, 204)
	kiosk.expect("GET", bPath, nil, nil, 404)
	f.anon.expect("POST", "/api/t1/kiosk/"+kioskToken+"/session", nil, nil, 404)
	// Repeated failures from one source are throttled.
	for i := 0; i < 25; i++ {
		if r := f.anon.do("POST", "/api/t1/kiosk/"+kioskToken+"/session", nil, nil); r.status == 429 {
			break
		}
	}

	// Legacy URL shapes.
	r = f.owner.expect("GET", fmt.Sprintf("/ch/channel.html?id=%d", ch), nil, nil, 302)
	if r.header.Get("Location") != fmt.Sprintf("/boards/%d", board) {
		t.Fatalf("legacy channel page %v", r.header)
	}
	r = f.anon.expect("GET", fmt.Sprintf("/ch/channel.html?id=%d", ch), nil, nil, 302)
	if !strings.HasPrefix(r.header.Get("Location"), "/login?next=") {
		t.Fatalf("legacy channel page, anonymous %v", r.header)
	}

	f.checkCovered(implementedMonitors)
	var sb strings.Builder
	_ = json.NewEncoder(&sb).Encode(f.ct.seen["exchangeKioskLink"])
	if !f.ct.seen["exchangeKioskLink"][429] {
		t.Errorf("no 429 from the kiosk exchange: %s", sb.String())
	}
}

// TestContractMonitorsOperationsExist keeps implementedMonitors in step
// with the document.
func TestContractMonitorsOperationsExist(t *testing.T) {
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
	for op := range implementedMonitors {
		if !ops[op] {
			t.Errorf("%s is not in api/openapi.yaml", op)
		}
	}
}
