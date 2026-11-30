// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

// native is the fixture of the native-API services: an owner, another
// member, a viewer and an administrator (ids 70001..70004).
type native struct {
	t                           *testing.T
	st                          *sqlite.DB
	clock                       *core.FakeClock
	set                         *settingsBox
	ch                          *core.ChannelService
	pts                         *core.PointService
	bd                          *core.BoardService
	owner, other, viewer, admin domain.Actor
}

type settingsBox struct{ s config.Snapshot }

func (b *settingsBox) Settings() config.Snapshot { return b.s }

func newNative(t *testing.T, overrides map[string]any) *native {
	t.Helper()
	st, err := sqlite.Open(t.Context(), sqlite.Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	snap, err := config.NewSnapshot(overrides)
	if err != nil {
		t.Fatal(err)
	}
	n := &native{t: t, st: st, clock: core.NewFakeClock(t0), set: &settingsBox{snap}}
	n.ch = core.NewChannels(st, n.set, n.clock, nil)
	n.pts = core.NewPoints(st, n.set, n.clock, nil)
	n.bd = core.NewBoards(st, n.set, n.clock, nil)
	mk := func(id int64, role domain.Role) domain.Actor {
		if _, err := st.Users().Create(t.Context(), store.UserCreate{ID: id, Email: strings.Repeat("u", int(id-70000)) + "@example.invalid",
			Name: "User " + string(rune('A'+id-70001)), Role: role, Now: t0}); err != nil {
			t.Fatal(err)
		}
		return domain.Actor{UserID: id, Role: role, Session: domain.SessionFull}
	}
	n.owner, n.other = mk(70001, domain.RoleMember), mk(70002, domain.RoleMember)
	n.viewer, n.admin = mk(70003, domain.RoleViewer), mk(70004, domain.RoleAdmin)
	return n
}

func (n *native) create(a domain.Actor) domain.ChannelView {
	n.t.Helper()
	v, err := n.ch.Create(n.t.Context(), a, core.ChannelInput{})
	if err != nil {
		n.t.Fatal(err)
	}
	return v
}

// ingest stores points at the fake clock, one request.
func (n *native) ingest(ch int64, pts ...domain.Point) {
	n.t.Helper()
	now := n.clock.Now()
	if _, err := n.st.Points().Ingest(n.t.Context(), store.IngestBatch{Channel: ch, Points: pts, Now: now.UnixMilli(),
		Day: now.In(time.FixedZone("JST", 9*3600)).Format("2006-01-02")}); err != nil {
		n.t.Fatal(err)
	}
}

func pt(created time.Time, fields map[int]float64) domain.Point {
	p := domain.Point{Created: created.UnixMilli()}
	for f, v := range fields {
		p.SetValue(f-1, v)
	}
	return p
}

func isHex16(s string) bool {
	if len(s) != 16 {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}

func TestChannelCreateAndAccess(t *testing.T) {
	n := newNative(t, nil)
	ctx := t.Context()
	v := n.create(n.owner)
	c := v.Channel
	if c.ID < 1_000_000 || c.UserID != 70001 || !isHex16(c.WriteKey) || !isHex16(c.ReadKey) || c.WriteKey == c.ReadKey {
		t.Fatalf("created %+v", c)
	}
	if c.DefaultBoard == 0 || c.Fields != domain.DefaultFields() || v.Charts != 0 || v.State.LastPoint != nil {
		t.Fatalf("defaults %+v", v)
	}
	b, err := n.st.Boards().Get(ctx, c.DefaultBoard)
	if err != nil || !b.FirstTime || b.Channel != c.ID || b.UserID != 70001 || b.Visibility != domain.VisibilityPrivate {
		t.Fatalf("default board %+v %v", b, err)
	}
	if list, err := n.ch.List(ctx, n.owner); err != nil || len(list) != 1 || list[0].Channel.ID != c.ID {
		t.Fatalf("owner list %v %v", list, err)
	}
	if list, err := n.ch.List(ctx, n.other); err != nil || len(list) != 0 {
		t.Fatalf("other list %v %v", list, err)
	}
	if _, err := n.ch.Get(ctx, n.other, c.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("other get: %v", err)
	}
	if _, err := n.ch.Get(ctx, n.admin, c.ID); err != nil {
		t.Fatalf("admin get: %v", err)
	}
	if _, err := n.ch.Get(ctx, n.owner, 999); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	for _, a := range []domain.Actor{n.viewer, {}, {Session: domain.SessionKioskLink, BoardID: b.ID}} {
		if _, err := n.ch.Create(ctx, a, core.ChannelInput{}); !errors.Is(err, core.ErrForbidden) {
			t.Errorf("create as %+v: %v", a, err)
		}
	}
	if _, err := n.ch.List(ctx, domain.Actor{}); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("anonymous list: %v", err)
	}
}

func TestChannelCreateWithSettingsAndQuota(t *testing.T) {
	n := newNative(t, map[string]any{config.KeyQuotaMaxCh: 2, config.KeyQuotaMaxBd: 1})
	ctx := t.Context()
	name, public, zone := "温室", true, domain.ZoneUTC
	lat, lng := 35.0, 135.0
	v, err := n.ch.Create(ctx, n.owner, core.ChannelInput{Name: &name, Public: &public, CreatedZone: &zone, Lat: &lat, Lng: &lng})
	if err != nil || v.Channel.Name != name || !v.Channel.Public || v.Channel.CreatedZone != zone || v.Channel.Lat != 35 || v.Channel.Lng != 135 {
		t.Fatalf("create with settings %+v %v", v.Channel, err)
	}
	n.create(n.owner) // default boards never count toward maxBd = 1
	_, err = n.ch.Create(ctx, n.owner, core.ChannelInput{})
	var q *store.QuotaError
	if !errors.As(err, &q) || q.Limit != "maxCh" || q.Max != 2 {
		t.Fatalf("third channel: %v", err)
	}
}

func TestChannelUpdate(t *testing.T) {
	n := newNative(t, nil)
	ctx := t.Context()
	c := n.create(n.owner).Channel
	name, desc := "Greenhouse", "first line\nsecond line"
	fields := domain.DefaultFields()
	fields[0] = domain.Field{Name: "温度 (°C)", Color: "2"}
	n.clock.Advance(time.Minute)
	v, err := n.ch.Update(ctx, n.owner, c.ID, core.ChannelInput{Name: &name, Desc: &desc, Fields: &fields})
	if err != nil || v.Channel.Name != name || v.Channel.Desc != desc || v.Channel.Fields[0].Name != "温度 (°C)" ||
		v.Channel.Fields[0].Color != "2" || !v.Channel.Modified.After(c.Modified) {
		t.Fatalf("update %+v %v", v.Channel, err)
	}
	// Merge: absent members stay.
	other := "Other"
	if v, err = n.ch.Update(ctx, n.owner, c.ID, core.ChannelInput{Name: &other}); err != nil || v.Channel.Desc != desc {
		t.Fatalf("merge %+v %v", v.Channel, err)
	}
	if _, err := n.ch.Update(ctx, n.other, c.ID, core.ChannelInput{Name: &name}); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("other user: %v", err)
	}
	cap := int64(10)
	if _, err := n.ch.Update(ctx, n.owner, c.ID, core.ChannelInput{DailyCap: &cap}); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("limits as member: %v", err)
	}
	if v, err := n.ch.Update(ctx, n.admin, c.ID, core.ChannelInput{DailyCap: &cap}); err != nil || v.Channel.DailyCap == nil || *v.Channel.DailyCap != 10 {
		t.Fatalf("limits as admin: %+v %v", v.Channel, err)
	}

	long := strings.Repeat("あ", 81)
	ctrl := "a\x07b"
	badFields := domain.DefaultFields()
	badFields[2].Color = "13"
	badFields[3].Name = strings.Repeat("x", 81)
	lat := 91.0
	photo := "http://example.invalid/a.png"
	zone := domain.CreatedZone("mars")
	th := map[string]float64{"d9": 1}
	desc257 := strings.Repeat("d", 257)
	tests := []struct {
		in    core.ChannelInput
		field string
	}{
		{core.ChannelInput{Name: &long}, "name"},
		{core.ChannelInput{Name: &ctrl}, "name"},
		{core.ChannelInput{Desc: &desc257}, "description"},
		{core.ChannelInput{Fields: &badFields}, "fields/2/color"},
		{core.ChannelInput{Lat: &lat}, "location"},
		{core.ChannelInput{Lat: &lat, Lng: &lat}, "location"},
		{core.ChannelInput{PhotoID: &photo}, "photo"},
		{core.ChannelInput{CreatedZone: &zone}, "createdZone"},
		{core.ChannelInput{Thresh: &th}, "thresholds"},
	}
	for _, tt := range tests {
		_, err := n.ch.Update(ctx, n.owner, c.ID, tt.in)
		var inv *domain.InvalidError
		if !errors.As(err, &inv) || inv.Fields[0].Field != tt.field {
			t.Errorf("%s: %v", tt.field, err)
		}
	}
	if utf8.RuneCountInString(long) != 81 {
		t.Fatal("test data")
	}
	for name, err := range map[string]error{
		"delete":     n.ch.Delete(ctx, n.owner, c.ID),
		"devicekeys": n.ch.SetDeviceKeys(ctx, n.owner, c.ID, nil),
	} {
		if !errors.Is(err, core.ErrNotImplemented) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSeries(t *testing.T) {
	n := newNative(t, map[string]any{config.KeyReadMaxRows: 5})
	ctx := t.Context()
	c := n.create(n.owner).Channel
	base := time.Date(2026, 11, 29, 14, 30, 0, 0, time.UTC) // 23:30 JST
	for i := 0; i < 8; i++ {
		n.ingest(c.ID, pt(base.Add(time.Duration(i)*20*time.Minute), map[int]float64{1: float64(i), 2: float64(i * 10)}))
	}
	q := func(sq core.SeriesQuery) core.Series {
		t.Helper()
		sq.Channel = c.ID
		s, err := n.pts.Series(ctx, n.owner, sq)
		if err != nil {
			t.Fatalf("%+v: %v", sq, err)
		}
		return s
	}
	values := func(s core.Series) []float64 {
		var out []float64
		for _, p := range s.Rows {
			v, _ := p.Value(0)
			out = append(out, v)
		}
		return out
	}
	if got := values(q(core.SeriesQuery{N: 3})); !equal(got, []float64{7, 6, 5}) {
		t.Fatalf("latest n=3: %v", got)
	}
	if got := values(q(core.SeriesQuery{N: 2, Skip: 3})); !equal(got, []float64{4, 3}) {
		t.Fatalf("skip: %v", got)
	}
	if got := values(q(core.SeriesQuery{N: 100})); len(got) != 5 {
		t.Fatalf("read.max_rows cap: %v", got)
	}
	all := q(core.SeriesQuery{N: 5})
	mid := all.Rows[2].Seq
	inc := q(core.SeriesQuery{N: 5, AfterSeq: mid})
	if got := values(inc); !equal(got, []float64{7, 6}) || inc.LastSeq != all.Rows[0].Seq {
		t.Fatalf("after_seq: %v last %d", got, inc.LastSeq)
	}
	if none := q(core.SeriesQuery{AfterSeq: all.Rows[0].Seq}); len(none.Rows) != 0 || none.LastSeq != all.Rows[0].Seq {
		t.Fatalf("no new rows: %+v", none)
	}
	// Day mode: the JST day 2026-11-30 starts at 15:00 UTC.
	if got := values(q(core.SeriesQuery{Mode: "day", Date: "2026-11-30"})); !equal(got, []float64{7, 6, 5, 4, 3, 2}) {
		t.Fatalf("day JST: %v", got)
	}
	if got := values(q(core.SeriesQuery{Date: "2026-11-29", TZ: "UTC"})); len(got) != 8 {
		t.Fatalf("day UTC: %v", got)
	}
	from, to := base.Add(20*time.Minute), base.Add(60*time.Minute)
	if got := values(q(core.SeriesQuery{From: &from, To: &to})); !equal(got, []float64{3, 2, 1}) {
		t.Fatalf("range: %v", got)
	}
	s := q(core.SeriesQuery{N: 1, Fields: []int{2}})
	if v, ok := s.Rows[0].Value(1); !ok || v != 70 {
		t.Fatalf("fields=2: %+v", s.Rows[0])
	}
	if _, ok := s.Rows[0].Value(0); ok {
		t.Fatal("d1 not stripped")
	}
	for _, bad := range []core.SeriesQuery{
		{BucketMin: 10}, {Agg: "sum"}, {TZ: "Mars/Base"}, {Mode: "day", Date: "yesterday"}, {Mode: "week"}, {From: &to, To: &from}, {Fields: []int{9}},
	} {
		bad.Channel = c.ID
		var inv *domain.InvalidError
		if _, err := n.pts.Series(ctx, n.owner, bad); !errors.As(err, &inv) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if _, err := n.pts.Series(ctx, n.other, core.SeriesQuery{Channel: c.ID}); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("other user: %v", err)
	}
}

func equal(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestBoardVisibility(t *testing.T) {
	n := newNative(t, nil)
	ctx := t.Context()
	c := n.create(n.owner).Channel
	bd := c.DefaultBoard
	anon := domain.Actor{}
	kiosk := domain.Actor{Session: domain.SessionKioskLink, BoardID: bd}
	otherKiosk := domain.Actor{Session: domain.SessionKioskLink, BoardID: bd + 1}
	setVis := func(v domain.Visibility) {
		if _, err := n.st.Boards().Update(ctx, bd, store.BoardPatch{Visibility: &v, Now: t0}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(label string, want map[string]bool) {
		t.Helper()
		for name, a := range map[string]domain.Actor{"owner": n.owner, "other": n.other, "viewer": n.viewer, "admin": n.admin,
			"anon": anon, "kiosk": kiosk, "otherKiosk": otherKiosk} {
			_, err := n.bd.Get(ctx, a, bd)
			if got := err == nil; got != want[name] {
				t.Errorf("%s: %s can read = %v (%v)", label, name, got, err)
			}
			if err != nil && !errors.Is(err, core.ErrNotFound) {
				t.Errorf("%s: %s: %v, want ErrNotFound", label, name, err)
			}
		}
	}
	check("private", map[string]bool{"owner": true, "admin": true, "kiosk": true})
	setVis(domain.VisibilityMembers)
	check("members", map[string]bool{"owner": true, "admin": true, "kiosk": true, "other": true, "viewer": true})
	setVis(domain.VisibilityPublic)
	check("public", map[string]bool{"owner": true, "admin": true, "kiosk": true, "other": true, "viewer": true, "anon": true})
	n.set.s, _ = n.set.s.With(config.KeyPublicRequireLogin, true)
	check("require_login", map[string]bool{"owner": true, "admin": true, "kiosk": true, "other": true, "viewer": true})
	n.set.s, _ = n.set.s.With(config.KeyPublicBoards, false)
	check("public.boards off", map[string]bool{"owner": true, "admin": true, "kiosk": true})

	v, err := n.bd.View(ctx, n.other, bd)
	if !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("view as other: %+v %v", v, err)
	}
	v, err = n.bd.View(ctx, n.owner, bd)
	if err != nil || !v.Editable || v.OwnerName != "User A" || v.Charts != 0 {
		t.Fatalf("view as owner: %+v %v", v, err)
	}
	if v, err = n.bd.View(ctx, n.admin, bd); err != nil || !v.Editable {
		t.Fatalf("view as admin: %+v %v", v, err)
	}
	if v, err = n.bd.View(ctx, kiosk, bd); err != nil || v.Editable {
		t.Fatalf("view as kiosk: %+v %v", v, err)
	}
}

func TestDefaultCharts(t *testing.T) {
	n := newNative(t, nil)
	ctx := t.Context()
	c := n.create(n.owner).Channel
	settled, err := n.bd.GenerateDefaultCharts(ctx, c.ID)
	if err != nil || settled {
		t.Fatalf("without data: %v %v", settled, err)
	}
	// A point with a location only leaves the board first-time as well.
	n.ingest(c.ID, domain.Point{Created: t0.UnixMilli(), HasLoc: true, Lat: 35, Lng: 135})
	if settled, err := n.bd.GenerateDefaultCharts(ctx, c.ID); err != nil || settled {
		t.Fatalf("location only: %v %v", settled, err)
	}
	if charts, err := n.bd.Charts(ctx, n.owner, c.DefaultBoard); err != nil || len(charts) != 0 {
		t.Fatalf("charts before data: %v %v", charts, err)
	}
	n.clock.Advance(time.Second)
	n.ingest(c.ID, pt(t0, map[int]float64{1: 20}), pt(t0.Add(time.Second), map[int]float64{1: 21, 3: 5, 4: 1, 6: 2, 8: 3}))
	// The first view generates them (one per field of the newest point).
	views, err := n.bd.ChartViews(ctx, n.owner, c.DefaultBoard)
	if err != nil || len(views) != 5 {
		t.Fatalf("charts after the first view: %d %v", len(views), err)
	}
	wantPos := [][3]int{{0, 0, 4}, {4, 0, 4}, {8, 0, 4}, {0, 3, 4}, {4, 3, 4}}
	wantField := []string{"d1", "d3", "d4", "d6", "d8"}
	for i, v := range views {
		ch := v.Chart
		if ch.Type != "line" || ch.InfoType != domain.InfoData || ch.Name != "" || ch.Channel != c.ID ||
			[3]int{ch.Left, ch.Top, ch.Width} != wantPos[i] || v.ChannelMissing || v.Fields != domain.DefaultFields() {
			t.Errorf("chart %d: %+v", i, v)
		}
		if !bytes.Contains(ch.Opts, []byte(`"`+wantField[i]+`":"0"`)) || !bytes.Contains(ch.Opts, []byte(`"n":300`)) {
			t.Errorf("chart %d options %s", i, ch.Opts)
		}
	}
	b, _ := n.st.Boards().Get(ctx, c.DefaultBoard)
	if b.FirstTime {
		t.Fatal("firstTime not cleared")
	}
	if settled, err := n.bd.GenerateDefaultCharts(ctx, c.ID); err != nil || !settled {
		t.Fatalf("second run: %v %v", settled, err)
	}
	if charts, _ := n.st.Boards().Charts(ctx, b.ID); len(charts) != 5 {
		t.Fatalf("not idempotent: %d charts", len(charts))
	}
	if cv, _ := n.ch.Get(ctx, n.owner, c.ID); cv.Charts != 5 {
		t.Fatalf("channel charts count %d", cv.Charts)
	}

	// Chart data: the chart's field and n, hidden rows left out.
	hide := true
	if _, err := n.st.Points().Annotate(ctx, c.ID, t0.Add(time.Second).UnixMilli(), store.Annotation{Hide: &hide}); err != nil {
		t.Fatal(err)
	}
	s, err := n.bd.ChartData(ctx, n.owner, views[0].Chart.ID, core.SeriesQuery{})
	if err != nil || len(s.Rows) != 1 {
		t.Fatalf("chart data %+v %v", s, err)
	}
	if v, _ := s.Rows[0].Value(0); v != 20 {
		t.Fatalf("chart data row %+v", s.Rows[0])
	}
	if _, err := n.bd.ChartData(ctx, n.other, views[0].Chart.ID, core.SeriesQuery{}); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("chart data as other: %v", err)
	}
	if _, err := n.bd.ChartData(ctx, n.owner, 999, core.SeriesQuery{}); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing chart: %v", err)
	}
	// A deleted channel leaves its charts in the "no channel" state.
	if err := n.st.Channels().Delete(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	views, err = n.bd.ChartViews(ctx, n.owner, b.ID)
	if err != nil || len(views) != 5 || !views[0].ChannelMissing {
		t.Fatalf("after channel deletion: %+v %v", views, err)
	}
	if s, err := n.bd.ChartData(ctx, n.owner, views[0].Chart.ID, core.SeriesQuery{}); err != nil || len(s.Rows) != 0 {
		t.Fatalf("data without channel: %+v %v", s, err)
	}
}

func TestDefaultChartsQuota(t *testing.T) {
	n := newNative(t, map[string]any{config.KeyQuotaMaxCharts: 2})
	c := n.create(n.owner).Channel
	n.ingest(c.ID, pt(t0, map[int]float64{1: 1, 2: 2, 3: 3}))
	if err := n.bd.EnsureDefaultCharts(t.Context(), c.ID); err != nil {
		t.Fatal(err)
	}
	if charts, _ := n.st.Boards().Charts(t.Context(), c.DefaultBoard); len(charts) != 2 {
		t.Fatalf("%d charts, quota 2", len(charts))
	}
}
