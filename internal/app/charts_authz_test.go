// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// TestChartEndpointsAuthorization is the authorisation table of the chart
// endpoints: GET /channels/{ch}/series and PATCH
// /channels/{ch}/points/{ts}/{seq} need a full session of the channel's
// owner or an administrator (others get 404, anonymous callers 401), and
// PATCH follows the CSRF rules of httpx. GET /charts/{id}/data sends the
// channel's thresholds, location and photo only for the tile types that
// draw them.
func TestChartEndpointsAuthorization(t *testing.T) {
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
	ctx := t.Context()

	const password = "a long test password"
	hash, err := a.native.auth.HashPassword(ctx, password)
	if err != nil {
		t.Fatal(err)
	}
	login := func(email string, role domain.Role) *http.Client {
		t.Helper()
		if _, err := a.Store.Users().Create(ctx, store.UserCreate{Email: email, PasswordHash: hash, Role: role, Now: clock.Now()}); err != nil {
			t.Fatal(err)
		}
		jar, _ := cookiejar.New(nil)
		c := &http.Client{Jar: jar}
		body := fmt.Sprintf(`{"email":%q,"password":%q}`, email, password)
		req, _ := http.NewRequest("POST", srv.URL+"/api/t1/session", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Tomoshibi-Request", "1")
		resp, err := c.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("login %s: %v %v", email, resp, err)
		}
		_ = resp.Body.Close()
		return c
	}
	admin := login("admin@example.invalid", domain.RoleAdmin)
	owner := login("owner@example.invalid", domain.RoleMember)
	other := login("other@example.invalid", domain.RoleMember)
	viewer := login("viewer@example.invalid", domain.RoleViewer)
	anon := &http.Client{}

	type reply struct {
		status int
		body   []byte
	}
	do := func(c *http.Client, method, path, body string, hdr map[string]string) reply {
		t.Helper()
		var rd io.Reader
		if body != "" {
			rd = strings.NewReader(body)
		}
		req, _ := http.NewRequest(method, srv.URL+path, rd)
		if method != "GET" {
			req.Header.Set("X-Tomoshibi-Request", "1")
			req.Header.Set("Origin", srv.URL)
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range hdr {
			if v == "" {
				req.Header.Del(k)
			} else {
				req.Header.Set(k, v)
			}
		}
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		return reply{resp.StatusCode, b}
	}

	// The owner's channel with one row, a location, a photo and thresholds.
	var ch struct {
		ID, DefaultBoard int64
	}
	r := do(owner, "POST", "/api/t1/channels", `{"location":[10.5,20.25],"photo":"https://example.invalid/p.png","thresholds":{"d1":2}}`, nil)
	if r.status != 201 {
		t.Fatalf("create channel: %d %s", r.status, r.body)
	}
	_ = json.Unmarshal(r.body, &ch)
	at := clock.Now().Add(-time.Minute).UnixMilli()
	if _, err := a.Store.Points().Ingest(ctx, store.IngestBatch{Channel: ch.ID, Now: clock.Now().UnixMilli(), Day: "2026-11-30",
		Points: []domain.Point{{Created: at, D: [8]float64{1}, Has: 1}}}); err != nil {
		t.Fatal(err)
	}
	rows, err := a.Store.Points().Query(ctx, store.PointQuery{Channel: ch.ID, From: at, To: at})
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %v %v", rows, err)
	}
	series := fmt.Sprintf("/api/t1/channels/%d/series", ch.ID)
	row := fmt.Sprintf("/api/t1/channels/%d/points/%d/%d", ch.ID, at, rows[0].Seq)
	cross := map[string]string{"Origin": "http://evil.example.invalid"}
	noHeader := map[string]string{"X-Tomoshibi-Request": ""}
	form := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}

	for _, tc := range []struct {
		name         string
		c            *http.Client
		method, path string
		body         string
		hdr          map[string]string
		want         int
	}{
		{"series owner", owner, "GET", series, "", nil, 200},
		{"series admin", admin, "GET", series, "", nil, 200},
		{"series other member", other, "GET", series, "", nil, 404},
		{"series viewer", viewer, "GET", series, "", nil, 404},
		{"series anonymous", anon, "GET", series, "", nil, 401},
		{"series aggregated owner", owner, "GET", series + "?bucket_min=10&agg=average", "", nil, 200},
		{"series aggregated other", other, "GET", series + "?bucket_min=10&agg=average", "", nil, 404},
		{"patch owner", owner, "PATCH", row, `{"comment":"by owner"}`, nil, 200},
		{"patch admin", admin, "PATCH", row, `{"hidden":true}`, nil, 200},
		{"patch other member", other, "PATCH", row, `{"hidden":false}`, nil, 404},
		{"patch viewer", viewer, "PATCH", row, `{"hidden":false}`, nil, 404},
		{"patch anonymous", anon, "PATCH", row, `{"hidden":false}`, nil, 401},
		{"patch without the CSRF header", owner, "PATCH", row, `{"hidden":false}`, noHeader, 403},
		{"patch from another origin", owner, "PATCH", row, `{"hidden":false}`, cross, 403},
		{"patch as a form", owner, "PATCH", row, "hidden=false", form, 415},
		{"patch unknown channel", owner, "PATCH", fmt.Sprintf("/api/t1/channels/999/points/%d/%d", at, rows[0].Seq), `{"hidden":false}`, nil, 404},
		{"patch malformed row", owner, "PATCH", fmt.Sprintf("/api/t1/channels/%d/points/x/1", ch.ID), `{"hidden":false}`, nil, 404},
	} {
		if got := do(tc.c, tc.method, tc.path, tc.body, tc.hdr); got.status != tc.want {
			t.Errorf("%s: %s %s = %d, want %d: %s", tc.name, tc.method, tc.path, got.status, tc.want, got.body)
		}
	}
	// The row carries the owner's comment and the administrator's flag; no
	// refused request changed it.
	rows, _ = a.Store.Points().Query(ctx, store.PointQuery{Channel: ch.ID, From: at, To: at})
	if rows[0].Cmnt != "by owner" || rows[0].Hide != domain.HideTrue {
		t.Fatalf("row after the table: %+v", rows[0])
	}

	// Tiles of each kind on the board, made public.
	mk := func(info domain.InfoType, typ, opts string) int64 {
		t.Helper()
		c, err := a.Store.Boards().CreateChart(ctx, store.ChartCreate{BoardID: ch.DefaultBoard, Channel: ch.ID, InfoType: info, Type: typ,
			Width: 4, Opts: []byte(opts), Now: clock.Now()})
		if err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	line := mk(domain.InfoData, "line", `{"d1":"0"}`)
	timeline := mk(domain.InfoData, "timeline", `{"d1":"0"}`)
	list := mk(domain.InfoData, "list", `{"d1":"0"}`)
	loc := mk(domain.InfoLoc, "loc", `{}`)
	photo := mk(domain.InfoPhoto, "photo", `{}`)
	data := func(c *http.Client, id int64) (int, map[string]json.RawMessage) {
		t.Helper()
		r := do(c, "GET", fmt.Sprintf("/api/t1/charts/%d/data", id), "", nil)
		var m map[string]json.RawMessage
		_ = json.Unmarshal(r.body, &m)
		return r.status, m
	}
	for _, id := range []int64{line, timeline, loc, photo} {
		if s, _ := data(anon, id); s != 404 {
			t.Errorf("private board, chart %d: anonymous got %d", id, s)
		}
	}
	public := domain.VisibilityPublic
	if _, err := a.Store.Boards().Update(ctx, ch.DefaultBoard, store.BoardPatch{Visibility: &public, Now: clock.Now()}); err != nil {
		t.Fatal(err)
	}
	extras := []string{"thresholds", "location", "photo"}
	for _, tc := range []struct {
		name string
		id   int64
		has  string // the one extra member the tile carries, "" = none
		rows int
	}{
		{"line", line, "", 0}, // its only row is hidden
		{"list", list, "", 0}, // hidden rows are listed for the owner only
		{"timeline", timeline, "thresholds", 0},
		{"location", loc, "location", 0},
		{"photo", photo, "photo", 0},
	} {
		for _, c := range []*http.Client{anon, other} {
			s, m := data(c, tc.id)
			if s != 200 {
				t.Fatalf("%s: %d", tc.name, s)
			}
			var got []map[string]any
			_ = json.Unmarshal(m["rows"], &got)
			if len(got) != tc.rows {
				t.Errorf("%s: %d rows, want %d", tc.name, len(got), tc.rows)
			}
			for _, k := range extras {
				if _, ok := m[k]; ok != (k == tc.has) {
					t.Errorf("%s: member %s present = %v", tc.name, k, ok)
				}
			}
		}
	}
	if _, m := data(owner, list); !strings.Contains(string(m["rows"]), `"hidden":true`) {
		t.Errorf("the owner's list misses the hidden row: %s", m["rows"])
	}
	if _, m := data(anon, timeline); string(m["thresholds"]) != `{"d1":2}` {
		t.Errorf("timeline thresholds %s", m["thresholds"])
	}
	// The owner's series read never carries tile extras.
	if r := do(owner, "GET", series, "", nil); strings.Contains(string(r.body), "thresholds") || strings.Contains(string(r.body), "photo") {
		t.Errorf("series carries tile extras: %s", r.body)
	}
}
