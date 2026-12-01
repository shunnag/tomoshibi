// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package storetest

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

func isQuota(err error, limit string, max int64) bool {
	var qe *store.QuotaError
	return errors.Is(err, store.ErrQuota) && errors.As(err, &qe) && qe.Limit == limit && qe.Max == max
}

func chartOn(board, user, ch int64) store.ChartCreate {
	return store.ChartCreate{BoardID: board, UserID: user, Channel: ch, InfoType: domain.InfoData, Now: now}
}

// testIDsAllKinds covers Appendix C item 17 for boards, charts, users and
// notification targets (C-34).
func testIDsAllKinds(t *testing.T, open Opener) {
	s := open(t)
	// Users.
	u1, err := s.Users().Create(ctx(t), store.UserCreate{Email: "a@example.invalid", Now: now})
	if err != nil || u1.ID != NativeStart {
		t.Fatalf("first native user = %d, %v", u1.ID, err)
	}
	if _, err := s.Users().Create(ctx(t), store.UserCreate{ID: NativeStart + 1, Email: "b@example.invalid", Now: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Users().Create(ctx(t), store.UserCreate{ID: 70001, Email: "c@example.invalid", Now: now}); err != nil {
		t.Fatal(err)
	}
	u3, err := s.Users().Create(ctx(t), store.UserCreate{Email: "d@example.invalid", Now: now})
	if err != nil || u3.ID != NativeStart+2 {
		t.Fatalf("native user after imports = %d, %v", u3.ID, err)
	}
	// Boards.
	b1, err := s.Boards().Create(ctx(t), store.BoardCreate{UserID: u1.ID, Now: now})
	if err != nil || b1.ID != NativeStart {
		t.Fatalf("first native board = %d, %v", b1.ID, err)
	}
	if _, err := s.Boards().Create(ctx(t), store.BoardCreate{ID: 105000, UserID: u1.ID, Now: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Boards().Create(ctx(t), store.BoardCreate{ID: 105000, UserID: u1.ID, Now: now}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("board id in use: %v", err)
	}
	if _, err := s.Boards().Create(ctx(t), store.BoardCreate{ID: NativeStart + 1, UserID: u1.ID, Now: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.Boards().Delete(ctx(t), b1.ID); err != nil {
		t.Fatal(err)
	}
	b2, err := s.Boards().Create(ctx(t), store.BoardCreate{UserID: u1.ID, Now: now})
	if err != nil || b2.ID != NativeStart+2 {
		t.Fatalf("native board after an import and a delete = %d, %v (ids are never reused)", b2.ID, err)
	}
	// Charts.
	c1, err := s.Boards().CreateChart(ctx(t), chartOn(b2.ID, u1.ID, 70001))
	if err != nil || c1.ID != NativeStart {
		t.Fatalf("first native chart = %d, %v", c1.ID, err)
	}
	imp := chartOn(b2.ID, u1.ID, 70001)
	imp.ID = 255000
	if _, err := s.Boards().CreateChart(ctx(t), imp); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Boards().CreateChart(ctx(t), imp); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("chart id in use: %v", err)
	}
	imp.ID = NativeStart + 1
	if _, err := s.Boards().CreateChart(ctx(t), imp); err != nil {
		t.Fatal(err)
	}
	c2, err := s.Boards().CreateChart(ctx(t), chartOn(b2.ID, u1.ID, 70001))
	if err != nil || c2.ID != NativeStart+2 {
		t.Fatalf("native chart after imports = %d, %v", c2.ID, err)
	}
	// Notification targets.
	t1, err := s.Notify().CreateTarget(ctx(t), store.TargetCreate{UserID: u1.ID, Service: domain.ServiceWebhook, ParamEnc: []byte{1}, Now: now})
	if err != nil || t1.ID != NativeStart || t1.Preset != "generic" {
		t.Fatalf("first native target = %+v, %v", t1, err)
	}
	if _, err := s.Notify().CreateTarget(ctx(t), store.TargetCreate{ID: NativeStart + 1, UserID: u1.ID, Service: domain.ServiceLINENotify, Now: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Notify().CreateTarget(ctx(t), store.TargetCreate{ID: NativeStart + 1, UserID: u1.ID, Service: domain.ServiceSlack, Now: now}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("target id in use: %v", err)
	}
	t3, err := s.Notify().CreateTarget(ctx(t), store.TargetCreate{UserID: u1.ID, Service: domain.ServiceSlack, Now: now})
	if err != nil || t3.ID != NativeStart+2 {
		t.Fatalf("native target after an import = %d, %v", t3.ID, err)
	}
	// A changed native start applies to later allocations only.
	s.Maintenance().SetNativeStart(2_000_000)
	b3, err := s.Boards().Create(ctx(t), store.BoardCreate{UserID: u1.ID, Now: now})
	if err != nil || b3.ID != 2_000_000 {
		t.Fatalf("board after SetNativeStart = %d, %v", b3.ID, err)
	}
}

func testDeviceKeys(t *testing.T, open Opener) {
	s := open(t)
	u := owner(t, s)
	c1 := newChannel(70001, u.ID)
	c1.DevKeys = []string{"AA:BB:CC:DD:EE:01", "ab+c%d"}
	ch1, _, err := s.Channels().Create(ctx(t), c1)
	if err != nil {
		t.Fatal(err)
	}
	if len(ch1.DevKeys) != 2 || ch1.DevKeys[0] != "AA:BB:CC:DD:EE:01" || ch1.DevKeys[1] != "ab+c%d" {
		t.Fatalf("DevKeys after Create = %q", ch1.DevKeys)
	}
	ch2 := channelFor2(t, s, 70002)
	if err := s.Channels().SetDeviceKeys(ctx(t), ch2, []string{"z", "y", "x"}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Channels().Get(ctx(t), ch2)
	if len(got.DevKeys) != 3 || got.DevKeys[0] != "z" || got.DevKeys[2] != "x" {
		t.Fatalf("order not kept: %q", got.DevKeys)
	}
	// A key of another channel of the same user is refused; nothing changes.
	if err := s.Channels().SetDeviceKeys(ctx(t), ch2, []string{"q", "AA:BB:CC:DD:EE:01"}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("key used by a sibling channel: %v", err)
	}
	got, _ = s.Channels().Get(ctx(t), ch2)
	if len(got.DevKeys) != 3 || got.DevKeys[0] != "z" {
		t.Fatalf("failed SetDeviceKeys changed the list: %q", got.DevKeys)
	}
	if err := s.Channels().SetDeviceKeys(ctx(t), ch2, []string{"d", "d"}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate within the list: %v", err)
	}
	// The same key for another user is fine.
	u2, err := s.Users().Create(ctx(t), store.UserCreate{Email: "other@example.invalid", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	c3 := newChannel(70003, u2.ID)
	c3.DevKeys = []string{"AA:BB:CC:DD:EE:01"}
	if _, _, err := s.Channels().Create(ctx(t), c3); err != nil {
		t.Fatalf("same device key for another user: %v", err)
	}
	keys, err := s.Channels().DeviceKeys(ctx(t), u.ID)
	if err != nil || len(keys) != 5 {
		t.Fatalf("DeviceKeys = %+v, %v", keys, err)
	}
	if keys[0] != (store.DeviceKey{Key: "AA:BB:CC:DD:EE:01", Channel: 70001, Pos: 0}) || keys[4] != (store.DeviceKey{Key: "x", Channel: 70002, Pos: 2}) {
		t.Fatalf("DeviceKeys order: %+v", keys)
	}
	if err := s.Channels().SetDeviceKeys(ctx(t), ch2, nil); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Channels().Get(ctx(t), ch2)
	if got.DevKeys == nil || len(got.DevKeys) != 0 {
		t.Fatalf("cleared list = %#v", got.DevKeys)
	}
	if err := s.Channels().SetDeviceKeys(ctx(t), 79999, []string{"a"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown channel: %v", err)
	}
}

func testChannelsUpdate(t *testing.T, open Opener) {
	s := open(t)
	ch := channelFor(t, s, 70001)
	later := now.Add(time.Hour)
	fields := domain.DefaultFields()
	fields[0] = domain.Field{Name: "温度 (℃)", Color: "5"}
	thresh := map[string]float64{"d1": 0.25}
	prop := []string{"co2map"}
	name, zone, pub := "部屋", domain.ZoneUTC, true
	lat, lng := 35.6, 139.7
	minInt, cap := int64(4000), int64(0)
	got, err := s.Channels().Update(ctx(t), ch.ID, store.ChannelPatch{Name: &name, Fields: &fields, Thresh: &thresh, Prop: &prop,
		CreatedZone: &zone, Public: &pub, Lat: &lat, Lng: &lng, MinIntervalMs: &minInt, DailyCap: &cap, Now: later})
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != name || got.Fields != fields || got.Thresh["d1"] != 0.25 || len(got.Prop) != 1 || got.CreatedZone != domain.ZoneUTC ||
		!got.Public || got.Lat != lat || got.Lng != lng || got.MinIntervalMs == nil || *got.MinIntervalMs != 4000 ||
		got.DailyCap == nil || *got.DailyCap != 0 || !got.Modified.Equal(later) || !got.Created.Equal(now) || got.WriteKey != ch.WriteKey {
		t.Fatalf("after Update: %+v", got)
	}
	reset, wk, bd := int64(-1), "c3d4e5f607182930", int64(0)
	got, err = s.Channels().Update(ctx(t), ch.ID, store.ChannelPatch{MinIntervalMs: &reset, WriteKey: &wk, DefaultBoard: &bd})
	if err != nil || got.MinIntervalMs != nil || got.WriteKey != wk || got.DefaultBoard != 0 || !got.Modified.Equal(later) {
		t.Fatalf("reset override / regenerate key / unlink board: %+v, %v", got, err)
	}
	if _, err := s.Channels().Update(ctx(t), 79999, store.ChannelPatch{Name: &name}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown channel: %v", err)
	}
	if n, err := s.Channels().CountByUser(ctx(t), ch.UserID); err != nil || n != 1 {
		t.Fatalf("CountByUser = %d, %v", n, err)
	}
	channelFor2(t, s, 70002)
	list, total, err := s.Channels().List(ctx(t), store.Page{Page: 2, PerPage: 1})
	if err != nil || total != 2 || len(list) != 1 || list[0].ID != 70002 {
		t.Fatalf("List page 2 = %+v, %d, %v", list, total, err)
	}
}

func testChannelDelete(t *testing.T, open Opener) {
	s := open(t)
	u := owner(t, s)
	c := newChannel(70001, u.ID)
	c.DevKeys = []string{"k1"}
	ch, board, err := s.Channels().Create(ctx(t), c)
	if err != nil {
		t.Fatal(err)
	}
	ingest(t, s, batchAt(ch.ID, nowMs, pt(1, 1)))
	if _, err := s.Monitors().PutAlive(ctx(t), ch.ID, store.MonitorSpec{AliveMinutes: 10, Now: now}); err != nil {
		t.Fatal(err)
	}
	chart, err := s.Boards().CreateChart(ctx(t), chartOn(board.ID, u.ID, ch.ID))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Channels().Delete(ctx(t), ch.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Channels().Get(ctx(t), ch.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("Get after Delete: %v", err)
	}
	if _, err := s.Channels().State(ctx(t), ch.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("State after Delete: %v", err)
	}
	if n, _ := s.Points().Count(ctx(t), ch.ID); n != 0 {
		t.Fatalf("%d points left", n)
	}
	if keys, _ := s.Channels().DeviceKeys(ctx(t), u.ID); len(keys) != 0 {
		t.Fatalf("device keys left: %+v", keys)
	}
	if _, err := s.Monitors().Alive(ctx(t), ch.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("monitor left: %v", err)
	}
	if _, err := s.Boards().Get(ctx(t), board.ID); err != nil {
		t.Fatalf("board removed: %v", err)
	}
	if got, err := s.Boards().Chart(ctx(t), chart.ID); err != nil || got.Channel != ch.ID {
		t.Fatalf("chart removed or changed: %+v, %v", got, err)
	}
	if err := s.Channels().Delete(ctx(t), ch.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second Delete: %v", err)
	}
}

func testBoardsEnsureDefault(t *testing.T, open Opener) {
	s := open(t)
	u := owner(t, s)
	ch, def, err := s.Channels().Create(ctx(t), newChannel(70001, u.ID))
	if err != nil {
		t.Fatal(err)
	}
	b, created, err := s.Boards().EnsureDefault(ctx(t), ch.ID, store.BoardCreate{Name: "x", FirstTime: true, Now: now})
	if err != nil || created || b.ID != def.ID {
		t.Fatalf("EnsureDefault with a default board = %+v, %v, %v", b, created, err)
	}
	if err := s.Boards().Delete(ctx(t), def.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Channels().Get(ctx(t), ch.ID); got.DefaultBoard != 0 {
		t.Fatalf("deleted default board still linked: %d", got.DefaultBoard)
	}
	b, created, err = s.Boards().EnsureDefault(ctx(t), ch.ID, store.BoardCreate{Name: "x", FirstTime: true, UserID: 42, Now: now})
	if err != nil || !created || b.ID == def.ID || b.UserID != u.ID || b.Channel != ch.ID || !b.FirstTime || b.Name != "x" {
		t.Fatalf("recreated default board = %+v, %v, %v", b, created, err)
	}
	if got, _ := s.Channels().Get(ctx(t), ch.ID); got.DefaultBoard != b.ID {
		t.Fatalf("recreated board not linked: %d", got.DefaultBoard)
	}
	again, created, err := s.Boards().EnsureDefault(ctx(t), ch.ID, store.BoardCreate{Now: now})
	if err != nil || created || again.ID != b.ID {
		t.Fatalf("EnsureDefault not idempotent: %+v, %v, %v", again, created, err)
	}
	if _, _, err := s.Boards().EnsureDefault(ctx(t), 79999, store.BoardCreate{Now: now}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown channel: %v", err)
	}
}

func testBoardsRepoint(t *testing.T, open Opener) {
	s := open(t)
	u := owner(t, s)
	ch, auto, err := s.Channels().Create(ctx(t), newChannel(70001, u.ID))
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := s.Boards().Create(ctx(t), store.BoardCreate{ID: 105000, UserID: u.ID, Channel: ch.ID, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	deleted, err := s.Boards().Repoint(ctx(t), ch.ID, legacy.ID)
	if err != nil || deleted != auto.ID {
		t.Fatalf("Repoint over an untouched auto board = %d, %v", deleted, err)
	}
	if _, err := s.Boards().Get(ctx(t), auto.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("untouched auto board kept: %v", err)
	}
	if got, _ := s.Channels().Get(ctx(t), ch.ID); got.DefaultBoard != legacy.ID {
		t.Fatalf("bd = %d, want %d", got.DefaultBoard, legacy.ID)
	}
	other, err := s.Boards().Create(ctx(t), store.BoardCreate{ID: 105001, UserID: u.ID, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	deleted, err = s.Boards().Repoint(ctx(t), ch.ID, other.ID)
	if err != nil || deleted != 0 {
		t.Fatalf("Repoint over a touched board = %d, %v", deleted, err)
	}
	if _, err := s.Boards().Get(ctx(t), legacy.ID); err != nil {
		t.Fatalf("touched board removed: %v", err)
	}
	if got, _ := s.Channels().Get(ctx(t), ch.ID); got.DefaultBoard != other.ID {
		t.Fatalf("bd = %d, want %d", got.DefaultBoard, other.ID)
	}
	if _, err := s.Boards().Repoint(ctx(t), ch.ID, 999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown board: %v", err)
	}
}

func testBoardsQuota(t *testing.T, open Opener) {
	s := open(t)
	u := owner(t, s)
	if _, _, err := s.Channels().Create(ctx(t), newChannel(70001, u.ID)); err != nil {
		t.Fatal(err)
	}
	// The default board created with the channel does not count.
	b, err := s.Boards().Create(ctx(t), store.BoardCreate{UserID: u.ID, MaxPerUser: 1, Now: now})
	if err != nil {
		t.Fatalf("first own board with maxBd=1: %v", err)
	}
	if _, err := s.Boards().Create(ctx(t), store.BoardCreate{UserID: u.ID, MaxPerUser: 1, Now: now}); !isQuota(err, "maxBd", 1) {
		t.Fatalf("second own board: %v", err)
	}
	// A default board is created even when the board quota is exhausted.
	c := newChannel(70002, u.ID)
	c.WriteKey, c.ReadKey = "b2c3d4e5f6071829", "e1d2c3b4a5968778"
	if _, def, err := s.Channels().Create(ctx(t), c); err != nil || def == nil {
		t.Fatalf("channel with default board at the board quota: %v", err)
	}
	for i := 0; i < 2; i++ {
		cc := chartOn(b.ID, u.ID, 70001)
		cc.MaxPerBoard = 2
		if _, err := s.Boards().CreateChart(ctx(t), cc); err != nil {
			t.Fatal(err)
		}
	}
	cc := chartOn(b.ID, u.ID, 70001)
	cc.MaxPerBoard = 2
	if _, err := s.Boards().CreateChart(ctx(t), cc); !isQuota(err, "maxCharts", 2) {
		t.Fatalf("third chart: %v", err)
	}
	if _, err := s.Boards().CreateChart(ctx(t), chartOn(999, u.ID, 70001)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("chart on an unknown board: %v", err)
	}
	if n, err := s.Boards().CountChartsByChannel(ctx(t), 70001); err != nil || n != 2 {
		t.Fatalf("CountChartsByChannel = %d, %v", n, err)
	}
}

func testBoardsLayout(t *testing.T, open Opener) {
	s := open(t)
	u := owner(t, s)
	b1, _ := s.Boards().Create(ctx(t), store.BoardCreate{UserID: u.ID, Now: now})
	b2, _ := s.Boards().Create(ctx(t), store.BoardCreate{UserID: u.ID, Now: now})
	c1, _ := s.Boards().CreateChart(ctx(t), chartOn(b1.ID, u.ID, 70001))
	c2, _ := s.Boards().CreateChart(ctx(t), chartOn(b1.ID, u.ID, 70001))
	foreign, _ := s.Boards().CreateChart(ctx(t), chartOn(b2.ID, u.ID, 70001))
	if c1.Width != 4 || c1.Type != "line" || string(c1.Opts) != "{}" {
		t.Fatalf("chart defaults: %+v", c1)
	}
	later := now.Add(time.Minute)
	h := 5
	if err := s.Boards().SetLayout(ctx(t), b1.ID, &h, []store.TilePos{{Chart: c1.ID, Left: 4, Top: 0, Width: 8}, {Chart: c2.ID, Left: 0, Top: 5, Width: 12}}, later); err != nil {
		t.Fatal(err)
	}
	charts, err := s.Boards().Charts(ctx(t), b1.ID)
	if err != nil || len(charts) != 2 || charts[0].ID != c1.ID || charts[0].Left != 4 || charts[0].Width != 8 || charts[1].Top != 5 || charts[1].Width != 12 {
		t.Fatalf("charts after SetLayout: %+v, %v", charts, err)
	}
	if got, _ := s.Boards().Get(ctx(t), b1.ID); got.ChartHeight != 5 || !got.Modified.Equal(later) {
		t.Fatalf("board after SetLayout: %+v", got)
	}
	h2 := 2
	err = s.Boards().SetLayout(ctx(t), b1.ID, &h2, []store.TilePos{{Chart: c1.ID, Left: 0, Width: 4}, {Chart: foreign.ID, Width: 4}}, later)
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("tile of another board: %v", err)
	}
	if got, _ := s.Boards().Get(ctx(t), b1.ID); got.ChartHeight != 5 {
		t.Fatalf("failed SetLayout changed the height to %d", got.ChartHeight)
	}
	if got, _ := s.Boards().Chart(ctx(t), c1.ID); got.Left != 4 {
		t.Fatalf("failed SetLayout moved a tile: %+v", got)
	}
	// UpdateChart and DeleteChart.
	name, typ := "気温", "gauge"
	got, err := s.Boards().UpdateChart(ctx(t), c1.ID, store.ChartPatch{Name: &name, Type: &typ, Opts: []byte(`{"n":100}`), Now: later})
	if err != nil || got.Name != name || got.Type != typ || string(got.Opts) != `{"n":100}` || got.InfoType != domain.InfoData {
		t.Fatalf("UpdateChart = %+v, %v", got, err)
	}
	if err := s.Boards().DeleteChart(ctx(t), c2.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Boards().DeleteChart(ctx(t), c2.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second DeleteChart: %v", err)
	}
	// Board update and listings.
	vis, desc := domain.VisibilityPublic, "説明"
	pub, err := s.Boards().Update(ctx(t), b2.ID, store.BoardPatch{Visibility: &vis, Desc: &desc, Now: later})
	if err != nil || pub.Visibility != vis || pub.Desc != desc {
		t.Fatalf("Board Update = %+v, %v", pub, err)
	}
	if err := s.Boards().TouchScore(ctx(t), 70001, 1764471600); err != nil {
		t.Fatal(err)
	}
	list, total, err := s.Boards().ListByVisibility(ctx(t), []domain.Visibility{domain.VisibilityPublic}, store.Page{})
	if err != nil || total != 1 || len(list) != 1 || list[0].ID != b2.ID || list[0].Score != 1764471600 {
		t.Fatalf("ListByVisibility = %+v, %d, %v", list, total, err)
	}
	if err := s.Boards().TouchScore(ctx(t), 70001, 5); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Boards().Get(ctx(t), b2.ID); got.Score != 1764471600 {
		t.Fatalf("TouchScore lowered the score to %d", got.Score)
	}
	mine, err := s.Boards().ListByUser(ctx(t), u.ID)
	if err != nil || len(mine) != 2 || mine[0].ID != b1.ID {
		t.Fatalf("ListByUser = %+v, %v", mine, err)
	}
	// Kiosk links.
	k, err := s.Boards().CreateKioskLink(ctx(t), domain.KioskLink{TokenHash: []byte{1, 2, 3}, BoardID: b2.ID, Label: "lobby", Created: now})
	if err != nil || k.ID == 0 || k.Label != "lobby" || k.RevokedAt != nil {
		t.Fatalf("CreateKioskLink = %+v, %v", k, err)
	}
	if _, err := s.Boards().CreateKioskLink(ctx(t), domain.KioskLink{TokenHash: []byte{1, 2, 3}, BoardID: b2.ID, Created: now}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate kiosk token: %v", err)
	}
	if err := s.Boards().RevokeKioskLink(ctx(t), k.ID, later); err != nil {
		t.Fatal(err)
	}
	got2, err := s.Boards().KioskLinkByHash(ctx(t), []byte{1, 2, 3})
	if err != nil || got2.RevokedAt == nil || !got2.RevokedAt.Equal(later) {
		t.Fatalf("KioskLinkByHash = %+v, %v", got2, err)
	}
	if links, _ := s.Boards().KioskLinks(ctx(t), b2.ID); len(links) != 1 {
		t.Fatalf("KioskLinks = %+v", links)
	}
	// Deleting a board removes its charts and kiosk links.
	if err := s.Boards().Delete(ctx(t), b2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Boards().Chart(ctx(t), foreign.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("chart of a deleted board: %v", err)
	}
	if _, err := s.Boards().KioskLinkByHash(ctx(t), []byte{1, 2, 3}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("kiosk link of a deleted board: %v", err)
	}
}

func testViewToken(t *testing.T, open Opener) {
	s := open(t)
	u := owner(t, s)
	b, _ := s.Boards().Create(ctx(t), store.BoardCreate{UserID: u.ID, Now: now})
	if _, err := s.Boards().CreateChart(ctx(t), chartOn(b.ID, u.ID, 70001)); err != nil {
		t.Fatal(err)
	}
	vis, token := domain.VisibilityPublic, "d2c3b4a596877869"
	if _, err := s.Boards().Update(ctx(t), b.ID, store.BoardPatch{Visibility: &vis, ViewToken: &token, Now: now}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Boards().ByViewToken(ctx(t), token)
	if err != nil || got.ID != b.ID || got.ViewToken != token {
		t.Fatalf("ByViewToken = %+v, %v", got, err)
	}
	if _, err := s.Boards().ByViewToken(ctx(t), ""); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("empty token: %v", err)
	}
	if _, err := s.Boards().ByViewToken(ctx(t), "0000000000000000"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown token: %v", err)
	}
	if ok, err := s.Boards().ChartsChannel(ctx(t), b.ID, 70001); err != nil || !ok {
		t.Fatalf("ChartsChannel(70001) = %v, %v", ok, err)
	}
	if ok, err := s.Boards().ChartsChannel(ctx(t), b.ID, 70002); err != nil || ok {
		t.Fatalf("ChartsChannel(70002) = %v, %v", ok, err)
	}
	if ok, err := s.Boards().ChannelOnPublicBoard(ctx(t), 70001); err != nil || !ok {
		t.Fatalf("ChannelOnPublicBoard = %v, %v", ok, err)
	}
	b2, _ := s.Boards().Create(ctx(t), store.BoardCreate{UserID: u.ID, Now: now})
	if _, err := s.Boards().Update(ctx(t), b2.ID, store.BoardPatch{ViewToken: &token}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("view token used twice: %v", err)
	}
	priv, clear := domain.VisibilityPrivate, ""
	if _, err := s.Boards().Update(ctx(t), b.ID, store.BoardPatch{Visibility: &priv, ViewToken: &clear, Now: now}); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Boards().ChannelOnPublicBoard(ctx(t), 70001); err != nil || ok {
		t.Fatalf("ChannelOnPublicBoard after unpublishing = %v, %v", ok, err)
	}
	if _, err := s.Boards().ByViewToken(ctx(t), token); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cleared token still found: %v", err)
	}
}

func testGenerateDefaultCharts(t *testing.T, open Opener) {
	s := open(t)
	u := owner(t, s)
	_, def, err := s.Channels().Create(ctx(t), newChannel(70001, u.ID))
	if err != nil {
		t.Fatal(err)
	}
	charts := []store.ChartCreate{chartOn(0, u.ID, 70001), chartOn(0, u.ID, 70001)}
	done, err := s.Boards().GenerateDefaultCharts(ctx(t), def.ID, charts)
	if err != nil || !done {
		t.Fatalf("first GenerateDefaultCharts = %v, %v", done, err)
	}
	done, err = s.Boards().GenerateDefaultCharts(ctx(t), def.ID, charts)
	if err != nil || done {
		t.Fatalf("second GenerateDefaultCharts = %v, %v", done, err)
	}
	list, _ := s.Boards().Charts(ctx(t), def.ID)
	if b, _ := s.Boards().Get(ctx(t), def.ID); len(list) != 2 || b.FirstTime {
		t.Fatalf("charts %d, FirstTime %v", len(list), b.FirstTime)
	}
	if _, err := s.Boards().GenerateDefaultCharts(ctx(t), 999, charts); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown board: %v", err)
	}
}

func testSessionsTokens(t *testing.T, open Opener) {
	s := open(t)
	u := owner(t, s)
	exp := now.Add(time.Hour)
	for i, h := range [][]byte{{1}, {2}, {3}} {
		if err := s.Sessions().Create(ctx(t), domain.Session{IDHash: h, UserID: u.ID, Created: now.Add(time.Duration(i) * time.Second), LastSeen: now, Expires: exp, IP: "192.0.2.1"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Sessions().Create(ctx(t), domain.Session{IDHash: []byte{1}, UserID: u.ID, Created: now, LastSeen: now, Expires: exp}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate session: %v", err)
	}
	got, err := s.Sessions().Get(ctx(t), []byte{1})
	if err != nil || got.UserID != u.ID || got.Kind != domain.SessionFull || got.IP != "192.0.2.1" || !got.Expires.Equal(exp) {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	later := exp.Add(time.Hour)
	if err := s.Sessions().Touch(ctx(t), []byte{1}, now.Add(time.Minute), later); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Sessions().Get(ctx(t), []byte{1}); !got.Expires.Equal(later) {
		t.Fatalf("Touch: %+v", got)
	}
	if n, err := s.Sessions().DeleteByUser(ctx(t), u.ID, []byte{1}); err != nil || n != 2 {
		t.Fatalf("DeleteByUser = %d, %v", n, err)
	}
	list, err := s.Sessions().ListByUser(ctx(t), u.ID)
	if err != nil || len(list) != 1 || !bytes.Equal(list[0].IDHash, []byte{1}) {
		t.Fatalf("ListByUser = %+v, %v", list, err)
	}
	if n, err := s.Maintenance().ReapSessions(ctx(t), later); err != nil || n != 1 {
		t.Fatalf("ReapSessions = %d, %v", n, err)
	}
	if _, err := s.Sessions().Get(ctx(t), []byte{1}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("reaped session: %v", err)
	}
	if err := s.Sessions().Delete(ctx(t), []byte{9}); err != nil {
		t.Fatalf("Delete of a missing session: %v", err)
	}
	// Tokens.
	tok := domain.UserToken{TokenHash: []byte{7}, Kind: domain.TokenReset, UserID: u.ID, Payload: "p", Expires: exp}
	if err := s.Users().CreateToken(ctx(t), tok); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Users().ConsumeToken(ctx(t), []byte{7}, domain.TokenActivation, now); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("wrong kind: %v", err)
	}
	if _, err := s.Users().ConsumeToken(ctx(t), []byte{7}, domain.TokenReset, exp); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expired: %v", err)
	}
	c, err := s.Users().ConsumeToken(ctx(t), []byte{7}, domain.TokenReset, now)
	if err != nil || c.UserID != u.ID || c.Payload != "p" || c.UsedAt == nil || !c.UsedAt.Equal(now) {
		t.Fatalf("ConsumeToken = %+v, %v", c, err)
	}
	if _, err := s.Users().ConsumeToken(ctx(t), []byte{7}, domain.TokenReset, now); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second use: %v", err)
	}
	// DeleteTokens removes the user's tokens of one kind only.
	for i, kind := range []domain.TokenKind{domain.TokenReset, domain.TokenReset, domain.TokenActivation} {
		if err := s.Users().CreateToken(ctx(t), domain.UserToken{TokenHash: []byte{20, byte(i)}, Kind: kind, UserID: u.ID, Expires: exp}); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := s.Users().DeleteTokens(ctx(t), u.ID, domain.TokenReset); err != nil || n != 3 { // two new ones and the used one
		t.Fatalf("DeleteTokens = %d, %v", n, err)
	}
	if _, err := s.Users().PeekToken(ctx(t), []byte{20, 0}, domain.TokenReset, now); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted reset token: %v", err)
	}
	if _, err := s.Users().ConsumeToken(ctx(t), []byte{20, 2}, domain.TokenActivation, now); err != nil {
		t.Fatalf("activation token after DeleteTokens(reset): %v", err)
	}
	if err := s.Users().CreateToken(ctx(t), domain.UserToken{TokenHash: []byte{8}, Kind: domain.TokenSetup, Expires: exp}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Maintenance().ReapTokens(ctx(t), now); err != nil || n != 1 {
		t.Fatalf("ReapTokens (used token) = %d, %v", n, err)
	}
	if n, err := s.Maintenance().ReapTokens(ctx(t), exp); err != nil || n != 1 {
		t.Fatalf("ReapTokens (expired token) = %d, %v", n, err)
	}
}

func testUsersListUpdate(t *testing.T, open Opener) {
	s := open(t)
	for _, e := range []string{"alice@example.invalid", "bob@example.invalid", "carol@example.invalid"} {
		if _, err := s.Users().Create(ctx(t), store.UserCreate{Email: e, Name: "N_" + e[:3], Now: now}); err != nil {
			t.Fatal(err)
		}
	}
	list, total, err := s.Users().List(ctx(t), store.UserQuery{Search: "B"})
	if err != nil || total != 1 || len(list) != 1 || list[0].Email != "bob@example.invalid" {
		t.Fatalf("search = %+v, %d, %v", list, total, err)
	}
	list, total, err = s.Users().List(ctx(t), store.UserQuery{Search: "_", Page: store.Page{Page: 2, PerPage: 2}})
	if err != nil || total != 3 || len(list) != 1 || list[0].Email != "carol@example.invalid" {
		t.Fatalf("literal _ search, page 2 = %+v, %d, %v", list, total, err)
	}
	u := list[0]
	name, key, role, maxCh, at := "キャロル", "0a1b2c3d4e5f607182", domain.RoleAdmin, int64(3), now.Add(time.Hour)
	got, err := s.Users().Update(ctx(t), u.ID, store.UserPatch{Name: &name, UserKey: &key, Role: &role, MaxCh: &maxCh, LastLogin: &at})
	if err != nil || got.Name != name || got.UserKey != key || got.Role != role || got.MaxCh == nil || *got.MaxCh != 3 || got.LastLogin == nil {
		t.Fatalf("Update = %+v, %v", got, err)
	}
	reset, empty := int64(-1), ""
	got, err = s.Users().Update(ctx(t), u.ID, store.UserPatch{MaxCh: &reset, UserKey: &empty})
	if err != nil || got.MaxCh != nil || got.UserKey != "" {
		t.Fatalf("reset = %+v, %v", got, err)
	}
	mail := "ALICE@example.invalid"
	if _, err := s.Users().Update(ctx(t), u.ID, store.UserPatch{Email: &mail}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("e-mail taken: %v", err)
	}
	if _, err := s.Users().Update(ctx(t), 42, store.UserPatch{Name: &name}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown user: %v", err)
	}
}

func testUsersDelete(t *testing.T, open Opener) {
	s := open(t)
	u := owner(t, s)
	c := newChannel(70001, u.ID)
	c.DevKeys = []string{"k"}
	ch, def, err := s.Channels().Create(ctx(t), c)
	if err != nil {
		t.Fatal(err)
	}
	ingest(t, s, batchAt(ch.ID, nowMs, pt(1, 1)))
	if _, err := s.Monitors().AddDataRule(ctx(t), ch.ID, store.MonitorSpec{Rule: domain.DataRule{Field: "d1", Num: 1, Calc: "avg", Eval: "gt", Val1: 1}, Now: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Boards().CreateChart(ctx(t), chartOn(def.ID, u.ID, ch.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Boards().CreateKioskLink(ctx(t), domain.KioskLink{TokenHash: []byte{5}, BoardID: def.ID, Created: now}); err != nil {
		t.Fatal(err)
	}
	tg, err := s.Notify().CreateTarget(ctx(t), store.TargetCreate{UserID: u.ID, Service: domain.ServiceSlack, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Notify().Enqueue(ctx(t), domain.OutboxItem{TargetID: tg.ID, Kind: "test", Payload: "{}", Created: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.Sessions().Create(ctx(t), domain.Session{IDHash: []byte{1}, UserID: u.ID, Created: now, LastSeen: now, Expires: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := s.Users().CreateToken(ctx(t), domain.UserToken{TokenHash: []byte{2}, Kind: domain.TokenReset, UserID: u.ID, Expires: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	// Another user charts the channel on a board of their own.
	other, _ := s.Users().Create(ctx(t), store.UserCreate{Email: "other@example.invalid", Now: now})
	ob, _ := s.Boards().Create(ctx(t), store.BoardCreate{UserID: other.ID, Now: now})
	oc, err := s.Boards().CreateChart(ctx(t), chartOn(ob.ID, other.ID, ch.ID))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Users().Delete(ctx(t), u.ID); err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		what string
		err  error
	}{
		{"user", errOf(s.Users().Get(ctx(t), u.ID))},
		{"channel", errOf(s.Channels().Get(ctx(t), ch.ID))},
		{"board", errOf(s.Boards().Get(ctx(t), def.ID))},
		{"kiosk link", errOf(s.Boards().KioskLinkByHash(ctx(t), []byte{5}))},
		{"target", errOf(s.Notify().Target(ctx(t), tg.ID))},
		{"session", errOf(s.Sessions().Get(ctx(t), []byte{1}))},
	}
	for _, c := range checks {
		if !errors.Is(c.err, store.ErrNotFound) {
			t.Errorf("%s after Users.Delete: %v", c.what, c.err)
		}
	}
	if n, _ := s.Points().Count(ctx(t), ch.ID); n != 0 {
		t.Errorf("%d points left", n)
	}
	if log, _ := s.Notify().Log(ctx(t), tg.ID, 0); len(log) != 0 {
		t.Errorf("outbox items left: %d", len(log))
	}
	if _, err := s.Users().ConsumeToken(ctx(t), []byte{2}, domain.TokenReset, now); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("token left: %v", err)
	}
	if got, err := s.Boards().Chart(ctx(t), oc.ID); err != nil || got.Channel != ch.ID {
		t.Errorf("another user's chart of the deleted channel: %+v, %v", got, err)
	}
	if err := s.Users().Delete(ctx(t), u.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("second Delete: %v", err)
	}
}

func errOf[T any](_ T, err error) error { return err }

func testMonitors(t *testing.T, open Opener) {
	s := open(t)
	ch := channelFor(t, s, 70001)
	m, err := s.Monitors().PutAlive(ctx(t), ch.ID, store.MonitorSpec{AliveMinutes: 30, NotifyID: 1_000_000, Active: true, Now: now})
	if err != nil || m.AliveMinutes != 30 || !m.Active || m.Kind != domain.MonitorAlive {
		t.Fatalf("PutAlive = %+v, %v", m, err)
	}
	m2, err := s.Monitors().PutAlive(ctx(t), ch.ID, store.MonitorSpec{AliveMinutes: 60, Now: now})
	if err != nil || m2.ID != m.ID || m2.AliveMinutes != 60 || m2.Active || m2.NotifyID != 0 {
		t.Fatalf("second PutAlive = %+v, %v (one alive monitor per channel)", m2, err)
	}
	if _, err := s.Monitors().PutAlive(ctx(t), 79999, store.MonitorSpec{AliveMinutes: 1, Now: now}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown channel: %v", err)
	}
	for i := 1; i <= 3; i++ {
		r := domain.DataRule{Field: "d1", Num: i, Calc: "avg", Eval: "in", Val1: float64(i), Val2: float64(i + 10)}
		x, err := s.Monitors().AddDataRule(ctx(t), ch.ID, store.MonitorSpec{Rule: r, Active: i != 2, Now: now})
		if err != nil || x.Pos != i-1 || x.Rule != r {
			t.Fatalf("AddDataRule %d = %+v, %v", i, x, err)
		}
	}
	r := domain.DataRule{Field: "d2", Num: 5, Calc: "max", Eval: "gt", Val1: 9}
	if x, err := s.Monitors().UpdateDataRule(ctx(t), ch.ID, 1, store.MonitorSpec{Rule: r, Active: true, Now: now}); err != nil || x.Rule != r || x.Pos != 1 {
		t.Fatalf("UpdateDataRule = %+v, %v", x, err)
	}
	if _, err := s.Monitors().UpdateDataRule(ctx(t), ch.ID, 7, store.MonitorSpec{Rule: r, Now: now}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("UpdateDataRule out of range: %v", err)
	}
	if err := s.Monitors().DeleteDataRule(ctx(t), ch.ID, 0); err != nil {
		t.Fatal(err)
	}
	rules, err := s.Monitors().DataRules(ctx(t), ch.ID)
	if err != nil || len(rules) != 2 || rules[0].Pos != 0 || rules[0].Rule != r || rules[1].Pos != 1 || rules[1].Rule.Num != 3 {
		t.Fatalf("rules after delete = %+v, %v", rules, err)
	}
	active, err := s.Monitors().ListActive(ctx(t), domain.MonitorData)
	if err != nil || len(active) != 2 {
		t.Fatalf("ListActive(data) = %+v, %v", active, err)
	}
	if active, _ := s.Monitors().ListActive(ctx(t), domain.MonitorAlive); len(active) != 0 {
		t.Fatalf("ListActive(alive) = %+v", active)
	}
	mons, err := s.Monitors().ListByUser(ctx(t), ch.UserID)
	if err != nil || len(mons) != 3 {
		t.Fatalf("ListByUser = %+v, %v", mons, err)
	}
	armed := now.Add(time.Minute)
	if err := s.Monitors().SetLatch(ctx(t), rules[1].ID, true, &armed, armed); err != nil {
		t.Fatal(err)
	}
	rules, _ = s.Monitors().DataRules(ctx(t), ch.ID)
	if !rules[1].Notified || rules[1].ArmedAt == nil || !rules[1].ArmedAt.Equal(armed) || !rules[1].Updated.Equal(armed) {
		t.Fatalf("latch: %+v", rules[1])
	}
	if err := s.Monitors().SetLatch(ctx(t), rules[1].ID, false, nil, armed); err != nil {
		t.Fatal(err)
	}
	if err := s.Monitors().DeleteAlive(ctx(t), ch.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Monitors().Alive(ctx(t), ch.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("Alive after DeleteAlive: %v", err)
	}
}

func testOutbox(t *testing.T, open Opener) {
	s := open(t)
	u := owner(t, s)
	tg, err := s.Notify().CreateTarget(ctx(t), store.TargetCreate{UserID: u.ID, Name: "hook", Service: domain.ServiceWebhook, Preset: "ntfy", ParamEnc: []byte("enc"), MaxPerUser: 1, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Notify().CreateTarget(ctx(t), store.TargetCreate{UserID: u.ID, Service: domain.ServiceSlack, MaxPerUser: 1, Now: now}); !isQuota(err, "maxNtf", 1) {
		t.Fatalf("second target over the quota: %v", err)
	}
	name := "renamed"
	if got, err := s.Notify().UpdateTarget(ctx(t), tg.ID, store.TargetPatch{Name: &name, ParamEnc: []byte("enc2")}); err != nil || got.Name != name || string(got.ParamEnc) != "enc2" || got.Preset != "ntfy" {
		t.Fatalf("UpdateTarget = %+v, %v", got, err)
	}
	if list, _ := s.Notify().Targets(ctx(t), u.ID); len(list) != 1 {
		t.Fatalf("Targets = %+v", list)
	}
	ids := make([]int64, 3)
	for i := range ids {
		id, err := s.Notify().Enqueue(ctx(t), domain.OutboxItem{TargetID: tg.ID, Channel: 70001, Kind: "data", Payload: `{"i":1}`,
			NextTry: now.Add(time.Duration(i) * time.Minute), Created: now})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = id
	}
	due, err := s.Notify().Due(ctx(t), now.Add(time.Minute), 10)
	if err != nil || len(due) != 2 || due[0].ID != ids[0] || due[1].ID != ids[1] || due[0].State != domain.OutboxPending || due[0].Channel != 70001 {
		t.Fatalf("Due = %+v, %v", due, err)
	}
	if err := s.Notify().MarkSent(ctx(t), ids[0], now); err != nil {
		t.Fatal(err)
	}
	if err := s.Notify().MarkFailed(ctx(t), ids[1], 1, now.Add(time.Hour), "timeout", false); err != nil {
		t.Fatal(err)
	}
	if err := s.Notify().MarkFailed(ctx(t), ids[2], 5, now, "gone", true); err != nil {
		t.Fatal(err)
	}
	if due, _ := s.Notify().Due(ctx(t), now.Add(time.Minute), 10); len(due) != 0 {
		t.Fatalf("Due after marking = %+v", due)
	}
	if due, _ := s.Notify().Due(ctx(t), now.Add(time.Hour), 1); len(due) != 1 || due[0].ID != ids[1] || due[0].Attempts != 1 || due[0].LastError != "timeout" {
		t.Fatalf("retry Due = %+v", due)
	}
	log, err := s.Notify().Log(ctx(t), tg.ID, 10)
	if err != nil || len(log) != 3 || log[0].ID != ids[2] || log[0].State != domain.OutboxFailed || log[2].State != domain.OutboxSent || log[2].SentAt == nil {
		t.Fatalf("Log = %+v, %v", log, err)
	}
	if err := s.Notify().DeleteTarget(ctx(t), tg.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Notify().Target(ctx(t), tg.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted target: %v", err)
	}
}

func testImports(t *testing.T, open Opener) {
	s := open(t)
	ch := channelFor(t, s, 70001)
	other := channelFor2(t, s, 70002)
	ingest(t, s, batchAt(ch.ID, nowMs, pt(100, 1)))
	sum := []byte("0123456789abcdef0123456789abcdef")
	b, err := s.Imports().CreateBatch(ctx(t), domain.ImportBatch{UserID: ch.UserID, Channel: ch.ID, SHA256: sum, Filename: "a.csv", Created: now})
	if err != nil || b.ID == 0 || b.State != domain.ImportPreview {
		t.Fatalf("CreateBatch = %+v, %v", b, err)
	}
	if _, err := s.Imports().CreateBatch(ctx(t), domain.ImportBatch{UserID: ch.UserID, Channel: ch.ID, SHA256: sum, Filename: "b.csv", Created: now}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("same file twice: %v", err)
	}
	if _, err := s.Imports().CreateBatch(ctx(t), domain.ImportBatch{UserID: ch.UserID, Channel: other, SHA256: sum, Filename: "a.csv", Created: now}); err != nil {
		t.Fatalf("same file into another channel: %v", err)
	}
	rows := []domain.Point{pt(100, 1), pt(200, 2), pt(300, 3)}
	n, err := s.Imports().AppendRows(ctx(t), b.ID, rows, true)
	if err != nil || n != 2 {
		t.Fatalf("AppendRows with duplicate skipping = %d, %v", n, err)
	}
	n, err = s.Imports().AppendRows(ctx(t), b.ID, []domain.Point{pt(200, 2)}, false)
	if err != nil || n != 1 {
		t.Fatalf("AppendRows without skipping = %d, %v", n, err)
	}
	got, _ := s.Imports().Batch(ctx(t), b.ID)
	if got.Rows != 3 {
		t.Fatalf("batch rows = %d", got.Rows)
	}
	got2 := query(t, s, all(ch.ID))
	if len(got2) != 4 || got2[0].Batch != b.ID || got2[3].Batch != 0 {
		t.Fatalf("rows after import: %+v", got2)
	}
	st, _ := s.Channels().State(ctx(t), ch.ID)
	if st.DayCount != 1 || st.LastPost != nowMs {
		t.Fatalf("import touched the derived state: %+v", st)
	}
	if err := s.Imports().Commit(ctx(t), b.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Imports().Rollback(ctx(t), b.ID); err != nil {
		t.Fatal(err)
	}
	wantD1(t, query(t, s, all(ch.ID)), 1)
	if got, _ := s.Imports().Batch(ctx(t), b.ID); got.State != domain.ImportRolledBack {
		t.Fatalf("state after Rollback: %s", got.State)
	}
	if _, err := s.Imports().AppendRows(ctx(t), b.ID, rows, false); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("AppendRows to a rolled-back batch: %v", err)
	}
	if _, err := s.Imports().Batch(ctx(t), 999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown batch: %v", err)
	}
}

func testMaintenanceExtra(t *testing.T, open Opener) {
	s := open(t)
	ch := channelFor(t, s, 70001)
	ingest(t, s, batchAt(ch.ID, nowMs, pt(1, 1), pt(2, 2)))
	st, err := s.Maintenance().Stats(ctx(t))
	if err != nil || st.Points != 2 || st.Channels != 1 || st.Users != 1 || st.Boards != 1 || st.SizeBytes <= 0 {
		t.Fatalf("Stats = %+v, %v", st, err)
	}
	if _, err := s.Points().DeleteAll(ctx(t), ch.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Maintenance().Vacuum(ctx(t), 0); err != nil {
		t.Fatalf("Vacuum: %v", err)
	}
	path := filepath.Join(t.TempDir(), "snap.db")
	if err := s.Maintenance().Snapshot(ctx(t), path); err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Size() == 0 {
		t.Fatalf("snapshot file: %v", err)
	}
	if err := s.Maintenance().Snapshot(ctx(t), path); err == nil {
		t.Fatal("Snapshot overwrote an existing file")
	}
}
