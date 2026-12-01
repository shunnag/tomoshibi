// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

func ptr[T any](v T) *T { return &v }

// invalidFields returns the member names of an *InvalidError ("" when err
// is not one).
func invalidFields(err error) []string {
	var inv *domain.InvalidError
	if !errors.As(err, &inv) {
		return nil
	}
	var out []string
	for _, f := range inv.Fields {
		out = append(out, f.Field+":"+f.Code)
	}
	return out
}

func hasField(err error, want string) bool {
	for _, f := range invalidFields(err) {
		if f == want || strings.HasPrefix(f, want+":") {
			return true
		}
	}
	return false
}

func opts(t *testing.T, c domain.Chart) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(c.Opts, &m); err != nil {
		t.Fatalf("options %s: %v", c.Opts, err)
	}
	return m
}

func TestBoardCreateListUpdateDelete(t *testing.T) {
	n := newNative(t, map[string]any{config.KeyQuotaMaxBd: 2})
	ctx := t.Context()
	c := n.create(n.owner).Channel // its default board is exempt from maxBd

	b, created, err := n.bd.Create(ctx, n.owner, core.BoardInput{Name: ptr("Floor 1"), Desc: ptr("line 1\nline 2"),
		Visibility: ptr(domain.VisibilityMembers), BgImage: ptr("https://example.invalid/plan.png"), ChartHeight: ptr(4)})
	if err != nil || !created || b.UserID != n.owner.UserID || b.Name != "Floor 1" || b.Visibility != domain.VisibilityMembers ||
		b.ChartHeight != 4 || b.BgImage != "https://example.invalid/plan.png" || b.FirstTime || b.Channel != 0 {
		t.Fatalf("create %+v %v %v", b, created, err)
	}
	if _, _, err := n.bd.Create(ctx, n.owner, core.BoardInput{}); err != nil {
		t.Fatalf("second board: %v", err)
	}
	_, _, err = n.bd.Create(ctx, n.owner, core.BoardInput{})
	var q *store.QuotaError
	if !errors.As(err, &q) || q.Limit != "maxBd" || q.Max != 2 {
		t.Fatalf("third board: %v", err)
	}
	for name, a := range map[string]domain.Actor{"viewer": n.viewer, "anonymous": {}, "kiosk": {Session: domain.SessionKioskLink, BoardID: b.ID}} {
		if _, _, err := n.bd.Create(ctx, a, core.BoardInput{}); !errors.Is(err, core.ErrForbidden) {
			t.Errorf("create as %s: %v", name, err)
		}
	}
	for _, tt := range []struct {
		in    core.BoardInput
		field string
	}{
		{core.BoardInput{Name: ptr(strings.Repeat("x", 81))}, "name"},
		{core.BoardInput{Desc: ptr(strings.Repeat("x", 257))}, "description"},
		{core.BoardInput{Visibility: ptr(domain.Visibility("world"))}, "visibility"},
		{core.BoardInput{BgImage: ptr("http://example.invalid/plan.png")}, "background"},
		{core.BoardInput{ChartHeight: ptr(1)}, "chartHeight"},
		{core.BoardInput{ChartHeight: ptr(25)}, "chartHeight"},
	} {
		if _, err := n.bd.Update(ctx, n.owner, b.ID, tt.in); !hasField(err, tt.field) {
			t.Errorf("%s: %v", tt.field, err)
		}
	}
	if _, err := n.bd.Update(ctx, n.owner, b.ID, core.BoardInput{Channel: c.ID}); !hasField(err, "channel:immutable") {
		t.Errorf("channel change: %v", err)
	}

	// Lists: own boards; other users' member and public boards.
	mine, err := n.bd.List(ctx, n.owner, "my")
	if err != nil || len(mine) != 3 {
		t.Fatalf("my boards %d %v", len(mine), err)
	}
	theirs, err := n.bd.List(ctx, n.other, "members")
	if err != nil || len(theirs) != 1 || theirs[0].ID != b.ID {
		t.Fatalf("members boards %+v %v", theirs, err)
	}
	if own, _ := n.bd.List(ctx, n.owner, "members"); len(own) != 0 {
		t.Fatalf("own boards in the members list: %+v", own)
	}
	if _, err := n.st.Boards().Update(ctx, c.DefaultBoard, store.BoardPatch{Visibility: ptr(domain.VisibilityPublic)}); err != nil {
		t.Fatal(err)
	}
	if theirs, _ := n.bd.List(ctx, n.viewer, "members"); len(theirs) != 2 {
		t.Fatalf("members list with a public board: %d", len(theirs))
	}
	n.set.s, _ = n.set.s.With(config.KeyPublicBoards, false)
	if theirs, _ := n.bd.List(ctx, n.viewer, "members"); len(theirs) != 1 {
		t.Fatalf("members list with public.boards off: %d", len(theirs))
	}
	if _, err := n.bd.List(ctx, n.owner, "all"); !hasField(err, "scope") {
		t.Fatalf("bad scope: %v", err)
	}
	if _, err := n.bd.List(ctx, domain.Actor{}, "my"); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("anonymous list: %v", err)
	}
	views, err := n.bd.ListViews(ctx, n.other, "members")
	if err != nil || len(views) != 1 || views[0].OwnerName != "User A" || views[0].Editable {
		t.Fatalf("views %+v %v", views, err)
	}

	// Who may change a board: owner and admin; readers get ErrForbidden,
	// everyone else ErrNotFound.
	n.clock.Advance(time.Minute)
	for name, tc := range map[string]struct {
		a    domain.Actor
		want error
	}{
		"owner":  {n.owner, nil},
		"admin":  {n.admin, nil},
		"other":  {n.other, core.ErrForbidden}, // members board: readable
		"viewer": {n.viewer, core.ErrForbidden},
		"anon":   {domain.Actor{}, core.ErrNotFound},
		"kiosk":  {domain.Actor{Session: domain.SessionKioskLink, BoardID: b.ID}, core.ErrForbidden},
	} {
		_, err := n.bd.Update(ctx, tc.a, b.ID, core.BoardInput{Name: ptr("by " + name)})
		if (tc.want == nil) != (err == nil) || tc.want != nil && !errors.Is(err, tc.want) {
			t.Errorf("update as %s: %v, want %v", name, err, tc.want)
		}
	}
	private, _, _ := n.bd.Create(ctx, n.admin, core.BoardInput{})
	if _, err := n.bd.Update(ctx, n.other, private.ID, core.BoardInput{}); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("update of a private board: %v", err)
	}
	// Merge: absent members stay.
	got, err := n.bd.Update(ctx, n.owner, b.ID, core.BoardInput{Desc: ptr("changed")})
	if err != nil || got.Desc != "changed" || got.ChartHeight != 4 || !got.Modified.After(b.Modified) {
		t.Fatalf("merge %+v %v", got, err)
	}

	// Deleting a default board unlinks it; POST /boards {ch} recreates it.
	if err := n.bd.Delete(ctx, n.other, c.DefaultBoard); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("delete as other: %v", err)
	}
	if err := n.bd.Delete(ctx, n.owner, c.DefaultBoard); err != nil {
		t.Fatal(err)
	}
	if cv, _ := n.ch.Get(ctx, n.owner, c.ID); cv.Channel.DefaultBoard != 0 {
		t.Fatalf("still linked to %d", cv.Channel.DefaultBoard)
	}
	if _, _, err := n.bd.Create(ctx, n.other, core.BoardInput{Channel: c.ID}); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("default board of another user's channel: %v", err)
	}
	again, created, err := n.bd.Create(ctx, n.owner, core.BoardInput{Channel: c.ID})
	if err != nil || !created || again.Channel != c.ID || !again.FirstTime || !again.AutoUntouched {
		t.Fatalf("recreated %+v %v %v", again, created, err)
	}
	same, created, err := n.bd.Create(ctx, n.owner, core.BoardInput{Channel: c.ID, Name: ptr("ignored")})
	if err != nil || created || same.ID != again.ID || same.Name != "" {
		t.Fatalf("idempotent %+v %v %v", same, created, err)
	}
}

func TestBoardLayout(t *testing.T) {
	n := newNative(t, nil)
	ctx := t.Context()
	c := n.create(n.owner).Channel
	bd := c.DefaultBoard
	mk := func(left, top int) domain.Chart {
		t.Helper()
		ch, err := n.bd.CreateChart(ctx, n.owner, bd, core.ChartInput{Channel: &c.ID, Left: &left, Top: &top,
			Opts: map[string]any{"d1": "0"}})
		if err != nil {
			t.Fatal(err)
		}
		return ch
	}
	a, b := mk(0, 0), mk(4, 0)
	other := n.create(n.owner).Channel
	foreign, err := n.bd.CreateChart(ctx, n.owner, other.DefaultBoard, core.ChartInput{Channel: &other.ID, Opts: map[string]any{"d1": "0"}})
	if err != nil {
		t.Fatal(err)
	}
	board, _ := n.st.Boards().Get(ctx, bd)
	if board.AutoUntouched || board.FirstTime {
		t.Fatalf("a chart added by hand: %+v", board)
	}

	n.clock.Advance(time.Minute)
	if err := n.bd.Layout(ctx, n.owner, bd, ptr(5), []core.TileLayout{{Chart: a.ID, Left: 6, Top: 2, Width: 6}}); err != nil {
		t.Fatal(err)
	}
	got, _ := n.st.Boards().Chart(ctx, a.ID)
	board, _ = n.st.Boards().Get(ctx, bd)
	if got.Left != 6 || got.Top != 2 || got.Width != 6 || board.ChartHeight != 5 {
		t.Fatalf("after layout: chart %+v board height %d", got, board.ChartHeight)
	}
	if unchanged, _ := n.st.Boards().Chart(ctx, b.ID); unchanged.Left != 4 {
		t.Fatalf("other tile moved: %+v", unchanged)
	}
	for _, tt := range []struct {
		h     *int
		tiles []core.TileLayout
		field string
	}{
		{ptr(1), nil, "chartHeight"},
		{nil, []core.TileLayout{{Chart: foreign.ID, Left: 0, Top: 0, Width: 4}}, "tiles/0/chart"},
		{nil, []core.TileLayout{{Chart: a.ID, Width: 4}, {Chart: a.ID, Width: 4}}, "tiles/1/chart"},
		{nil, []core.TileLayout{{Chart: a.ID, Left: 11, Width: 2}}, "tiles/0/left"},
		{nil, []core.TileLayout{{Chart: a.ID, Left: 0, Width: 1}}, "tiles/0/width"},
		{nil, []core.TileLayout{{Chart: a.ID, Left: 8, Width: 6}}, "tiles/0/width"},
		{nil, []core.TileLayout{{Chart: a.ID, Top: -1, Width: 4}}, "tiles/0/top"},
		{nil, []core.TileLayout{{Chart: a.ID, Top: 1001, Width: 4}}, "tiles/0/top"},
	} {
		if err := n.bd.Layout(ctx, n.owner, bd, tt.h, tt.tiles); !hasField(err, tt.field) {
			t.Errorf("%s: %v", tt.field, err)
		}
	}
	if err := n.bd.Layout(ctx, n.other, bd, ptr(3), nil); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("layout as other: %v", err)
	}
	if err := n.bd.Layout(ctx, n.admin, bd, ptr(3), nil); err != nil {
		t.Errorf("layout as admin: %v", err)
	}
}

func TestChartCreateAndOptions(t *testing.T) {
	n := newNative(t, map[string]any{config.KeyQuotaMaxCharts: 4, config.KeyReadMaxRows: 3000})
	ctx := t.Context()
	c := n.create(n.owner).Channel
	bd := c.DefaultBoard
	others := n.create(n.other).Channel

	ch, err := n.bd.CreateChart(ctx, n.owner, bd, core.ChartInput{Channel: &c.ID, Type: ptr("smooth"), Name: ptr("温度"),
		Opts: map[string]any{"d1": 0.0, "d2": "1", "d3": nil, "n": "120", "datepick": "false", "calc": "average",
			"calcrange": "10", "v0Min": "", "v0Max": "40", "v1Min": nil, "v1log": true, "opacity": 0.5, "zindex": "2",
			"GMin": "", "GMax": ""}})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"d1": "0", "d2": "1", "d3": "none", "d4": "none", "d8": "none", "n": 120.0, "datepick": false,
		"calc": "average", "calcrange": 10.0, "v0Min": "", "v0Max": 40.0, "v1Min": "", "v1log": true, "opacity": "0.5",
		"zindex": "2", "GMin": "", "GMax": ""}
	got := opts(t, ch)
	for k, v := range want {
		if got[k] != v {
			t.Errorf("option %s = %#v, want %#v", k, got[k], v)
		}
	}
	if ch.Type != "smooth" || ch.Name != "温度" || ch.Left != 0 || ch.Top != 0 || ch.Width != 4 || ch.InfoType != domain.InfoData {
		t.Fatalf("created %+v", ch)
	}
	// The next tile goes to the first free area.
	next, err := n.bd.CreateChart(ctx, n.owner, bd, core.ChartInput{Channel: &c.ID, Type: ptr("list"), Width: ptr(8)})
	if err != nil || next.Left != 4 || next.Top != 0 || next.Width != 8 {
		t.Fatalf("first free %+v %v", next, err)
	}
	third, err := n.bd.CreateChart(ctx, n.owner, bd, core.ChartInput{Channel: &c.ID, Type: ptr("gauge"), Opts: map[string]any{"d2": "0"}})
	if err != nil || third.Left != 0 || third.Top != 3 {
		t.Fatalf("below %+v %v", third, err)
	}

	for _, tt := range []struct {
		in    core.ChartInput
		field string
	}{
		{core.ChartInput{Type: ptr("line"), Opts: map[string]any{"d1": "0"}}, "channel:required"},
		{core.ChartInput{Channel: &others.ID, Opts: map[string]any{"d1": "0"}}, "channel:invalid"},
		{core.ChartInput{Channel: ptr(int64(999)), Opts: map[string]any{"d1": "0"}}, "channel:invalid"},
		{core.ChartInput{Channel: &c.ID, Type: ptr("pie"), Opts: map[string]any{"d1": "0"}}, "type"},
		{core.ChartInput{Channel: &c.ID, InfoType: "video"}, "infotype"},
		{core.ChartInput{Channel: &c.ID, Name: ptr(strings.Repeat("x", 33)), Opts: map[string]any{"d1": "0"}}, "name"},
		{core.ChartInput{Channel: &c.ID}, "options/d1:no_field"},
		{core.ChartInput{Channel: &c.ID, Type: ptr("scatter"), Opts: map[string]any{"d1": "0", "d2": "0"}}, "options/d1:xy_fields"},
		{core.ChartInput{Channel: &c.ID, Opts: map[string]any{"d1": "2"}}, "options/d1:invalid"},
		{core.ChartInput{Channel: &c.ID, Opts: map[string]any{"d1": "0", "n": 3001}}, "options/n:too_large"},
		{core.ChartInput{Channel: &c.ID, Opts: map[string]any{"d1": "0", "n": 1.5}}, "options/n:invalid"},
		{core.ChartInput{Channel: &c.ID, Opts: map[string]any{"d1": "0", "v0Min": 5, "v0Max": "5"}}, "options/v0Max:not_above_min"},
		{core.ChartInput{Channel: &c.ID, Opts: map[string]any{"d1": "0", "v1log": "true", "v1Min": -1}}, "options/v1log:negative_bound"},
		{core.ChartInput{Channel: &c.ID, Type: ptr("gauge"), Opts: map[string]any{"d1": "0", "GMin": 10}}, "options/GMax:incomplete_zone"},
		{core.ChartInput{Channel: &c.ID, Type: ptr("gauge"), Opts: map[string]any{"d1": "0", "RMin": 90, "RMax": 120}}, "options/RMax:invalid"},
		{core.ChartInput{Channel: &c.ID, Opts: map[string]any{"d1": "0", "opacity": "1.5"}}, "options/opacity:invalid"},
		{core.ChartInput{Channel: &c.ID, Opts: map[string]any{"d1": "0", "zindex": "x"}}, "options/zindex:invalid"},
		{core.ChartInput{Channel: &c.ID, Opts: map[string]any{"d1": "0", "calcrange": 7}}, "options/calcrange:invalid"},
		{core.ChartInput{Channel: &c.ID, Opts: map[string]any{"d1": "0", "v0Min": "1e999"}}, "options/v0Min:invalid"},
		{core.ChartInput{Channel: &c.ID, Opts: map[string]any{"d1": "0", "colour": "red"}}, "options/colour:unknown"},
		{core.ChartInput{Channel: &c.ID, Opts: map[string]any{"d1": "0"}, Left: ptr(10), Top: ptr(0), Width: ptr(4)}, "width"},
		{core.ChartInput{Channel: &c.ID, InfoType: domain.InfoLoc}, "channel:no_location"},
		{core.ChartInput{Channel: &c.ID, InfoType: domain.InfoPhoto}, "channel:no_photo"},
		{core.ChartInput{Channel: &c.ID, InfoType: domain.InfoLoc, Type: ptr("gauge")}, "type"},
	} {
		if _, err := n.bd.CreateChart(ctx, n.owner, bd, tt.in); !hasField(err, tt.field) {
			t.Errorf("%s: %v", tt.field, err)
		}
	}
	// A list and a box plot need no field.
	if _, err := n.bd.CreateChart(ctx, n.owner, bd, core.ChartInput{Channel: &c.ID, Type: ptr("boxplot")}); err != nil {
		t.Fatalf("boxplot: %v", err)
	}
	_, err = n.bd.CreateChart(ctx, n.owner, bd, core.ChartInput{Channel: &c.ID, Type: ptr("list")})
	var q *store.QuotaError
	if !errors.As(err, &q) || q.Limit != "maxCharts" || q.Max != 4 {
		t.Fatalf("fifth chart: %v", err)
	}

	// Location and photo tiles need the channel's location or photo; they
	// keep no chart type of their own.
	if _, err := n.ch.Update(ctx, n.owner, c.ID, core.ChannelInput{Lat: ptr(35.5), Lng: ptr(139.5), PhotoID: ptr("https://example.invalid/p.jpg")}); err != nil {
		t.Fatal(err)
	}
	b2, _, _ := n.bd.Create(ctx, n.owner, core.BoardInput{})
	loc, err := n.bd.CreateChart(ctx, n.owner, b2.ID, core.ChartInput{Channel: &c.ID, InfoType: domain.InfoLoc, Type: ptr("loc")})
	if err != nil || loc.InfoType != domain.InfoLoc || loc.Type != "line" {
		t.Fatalf("location tile %+v %v", loc, err)
	}
	photo, err := n.bd.CreateChart(ctx, n.owner, b2.ID, core.ChartInput{Channel: &c.ID, InfoType: domain.InfoPhoto, Opts: map[string]any{"opacity": ""}})
	if err != nil || photo.InfoType != domain.InfoPhoto {
		t.Fatalf("photo tile %+v %v", photo, err)
	}
	if _, err := n.bd.CreateChart(ctx, n.viewer, b2.ID, core.ChartInput{Channel: &c.ID, Opts: map[string]any{"d1": "0"}}); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("create as viewer on a private board: %v", err)
	}
	if _, err := n.bd.CreateChart(ctx, n.admin, b2.ID, core.ChartInput{Channel: &c.ID, Opts: map[string]any{"d1": "0"}}); err != nil {
		t.Fatalf("create as admin: %v", err)
	}
}

func TestChartUpdateDelete(t *testing.T) {
	n := newNative(t, nil)
	ctx := t.Context()
	c := n.create(n.owner).Channel
	c2 := n.create(n.owner).Channel
	ch, err := n.bd.CreateChart(ctx, n.owner, c.DefaultBoard, core.ChartInput{Channel: &c.ID,
		Opts: map[string]any{"d1": "0", "n": 50, "v0Min": 0, "v0Max": 10}})
	if err != nil {
		t.Fatal(err)
	}
	// Merge: the option object keeps what the request does not send.
	n.clock.Advance(time.Minute)
	up, err := n.bd.UpdateChart(ctx, n.owner, ch.ID, core.ChartInput{Type: ptr("column"), Name: ptr("Room"), Channel: &c2.ID,
		Opts: map[string]any{"d2": "1", "n": ""}})
	o := opts(t, up)
	if err != nil || up.Type != "column" || up.Name != "Room" || up.Channel != c2.ID || o["d1"] != "0" || o["d2"] != "1" ||
		o["n"] != "" || o["v0Max"] != 10.0 || !up.Modified.After(ch.Modified) {
		t.Fatalf("update %+v %v %v", up, o, err)
	}
	if up, err = n.bd.UpdateChart(ctx, n.owner, ch.ID, core.ChartInput{Left: ptr(8), Top: ptr(6)}); err != nil || up.Left != 8 || up.Top != 6 || up.Width != 4 {
		t.Fatalf("move %+v %v", up, err)
	}
	for _, tt := range []struct {
		in    core.ChartInput
		field string
	}{
		{core.ChartInput{InfoType: domain.InfoPhoto}, "infotype:immutable"},
		{core.ChartInput{Type: ptr("scatter"), Opts: map[string]any{"d2": "none"}}, "options/d1:xy_fields"},
		{core.ChartInput{Opts: map[string]any{"d1": "none", "d2": "none"}}, "options/d1:no_field"},
		{core.ChartInput{Opts: map[string]any{"v0Min": 11}}, "options/v0Max:not_above_min"},
		{core.ChartInput{Width: ptr(6)}, "width"},
		{core.ChartInput{Channel: ptr(int64(999))}, "channel"},
		{core.ChartInput{Name: ptr("a\x00b")}, "name"},
	} {
		if _, err := n.bd.UpdateChart(ctx, n.owner, ch.ID, tt.in); !hasField(err, tt.field) {
			t.Errorf("%s: %v", tt.field, err)
		}
	}
	// A stored legacy object that breaks a rule does not block an edit of
	// other members.
	legacy := []byte(`{"d1":"none","v0Min":9,"v0Max":1,"size":"m"}`)
	if _, err := n.st.Boards().UpdateChart(ctx, ch.ID, store.ChartPatch{Opts: legacy}); err != nil {
		t.Fatal(err)
	}
	if up, err = n.bd.UpdateChart(ctx, n.owner, ch.ID, core.ChartInput{Name: ptr("x"), Opts: map[string]any{"zindex": 3}}); err != nil || opts(t, up)["zindex"] != "3" || opts(t, up)["size"] != "m" {
		t.Fatalf("edit of a legacy object: %+v %v", up, err)
	}
	if _, err := n.bd.UpdateChart(ctx, n.other, ch.ID, core.ChartInput{Name: ptr("x")}); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("update as other: %v", err)
	}
	if _, err := n.bd.UpdateChart(ctx, n.owner, 999, core.ChartInput{}); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing chart: %v", err)
	}
	if v, err := n.bd.ChartView(ctx, n.owner, ch.ID); err != nil || v.ChannelMissing || v.Chart.Channel != c2.ID {
		t.Fatalf("chart view %+v %v", v, err)
	}
	if _, err := n.bd.Chart(ctx, n.other, ch.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("chart as other: %v", err)
	}
	if err := n.bd.DeleteChart(ctx, n.other, ch.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("delete as other: %v", err)
	}
	if err := n.bd.DeleteChart(ctx, n.owner, ch.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := n.bd.Chart(ctx, n.owner, ch.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("deleted chart: %v", err)
	}
}

func TestChannelDeleteKeysDeviceKeysData(t *testing.T) {
	n := newNative(t, map[string]any{config.KeyQuotaDevkeysPerChannel: 3})
	ctx := t.Context()
	c := n.create(n.owner).Channel
	c2 := n.create(n.owner).Channel
	theirs := n.create(n.other).Channel

	// Key regeneration replaces only the chosen key.
	got, err := n.ch.RegenerateKey(ctx, n.owner, c.ID, "write")
	if err != nil || got.WriteKey == c.WriteKey || !isHex16(got.WriteKey) || got.ReadKey != c.ReadKey {
		t.Fatalf("write key %+v %v", got, err)
	}
	got2, err := n.ch.RegenerateKey(ctx, n.admin, c.ID, "read")
	if err != nil || got2.ReadKey == c.ReadKey || got2.WriteKey != got.WriteKey {
		t.Fatalf("read key %+v %v", got2, err)
	}
	if _, err := n.ch.RegenerateKey(ctx, n.owner, c.ID, "user"); !hasField(err, "which") {
		t.Fatalf("which: %v", err)
	}
	if _, err := n.ch.RegenerateKey(ctx, n.other, c.ID, "write"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("other user: %v", err)
	}

	// Device keys: limits of SPEC 2.3, unique per user.
	if err := n.ch.SetDeviceKeys(ctx, n.owner, c.ID, []string{"node-1", "ノード2"}); err != nil {
		t.Fatal(err)
	}
	if v, _ := n.ch.Get(ctx, n.owner, c.ID); len(v.Channel.DevKeys) != 2 || v.Channel.DevKeys[1] != "ノード2" {
		t.Fatalf("stored %v", v.Channel.DevKeys)
	}
	for _, tt := range []struct {
		keys  []string
		field string
	}{
		{[]string{"a", "b", "c", "d"}, "deviceKeys:too_many"},
		{[]string{""}, "deviceKeys/0:required"},
		{[]string{strings.Repeat("k", 21)}, "deviceKeys/0:too_long"},
		{[]string{"ノードノードノード"}, "deviceKeys/0:too_long"}, // 27 bytes
		{[]string{"a\tb"}, "deviceKeys/0:invalid"},
		{[]string{"x", "x"}, "deviceKeys/1:duplicate"},
	} {
		if err := n.ch.SetDeviceKeys(ctx, n.owner, c2.ID, tt.keys); !hasField(err, tt.field) {
			t.Errorf("%v: %v", tt.keys, err)
		}
	}
	if err := n.ch.SetDeviceKeys(ctx, n.owner, c2.ID, []string{"node-1"}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("key of another channel of the same user: %v", err)
	}
	if err := n.ch.SetDeviceKeys(ctx, n.other, theirs.ID, []string{"node-1"}); err != nil {
		t.Fatalf("same key for another user: %v", err)
	}
	if err := n.ch.SetDeviceKeys(ctx, n.other, c.ID, nil); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("device keys of another user's channel: %v", err)
	}
	if err := n.ch.SetDeviceKeys(ctx, n.owner, c.ID, nil); err != nil {
		t.Fatal(err)
	}

	// Delete all data: the points go, the channel stays.
	n.ingest(c.ID, pt(t0, map[int]float64{1: 1}), pt(t0.Add(time.Second), map[int]float64{1: 2}))
	if err := n.pts.DeleteAll(ctx, n.other, c.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("delete data as other: %v", err)
	}
	if err := n.pts.DeleteAll(ctx, n.owner, c.ID); err != nil {
		t.Fatal(err)
	}
	if cnt, _ := n.st.Points().Count(ctx, c.ID); cnt != 0 {
		t.Fatalf("%d points left", cnt)
	}
	if v, err := n.ch.Get(ctx, n.owner, c.ID); err != nil || v.State.LastPoint != nil || v.State.LastPost == 0 {
		t.Fatalf("after deleting the data %+v %v", v.State, err)
	}

	// Delete the channel: charts referencing it remain without a channel.
	chart, err := n.bd.CreateChart(ctx, n.owner, c2.DefaultBoard, core.ChartInput{Channel: &c.ID, Opts: map[string]any{"d1": "0"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := n.ch.Delete(ctx, n.other, c.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("delete as other: %v", err)
	}
	if err := n.ch.Delete(ctx, n.owner, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := n.ch.Get(ctx, n.owner, c.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("deleted channel: %v", err)
	}
	if v, err := n.bd.ChartView(ctx, n.owner, chart.ID); err != nil || !v.ChannelMissing {
		t.Fatalf("chart of a deleted channel %+v %v", v, err)
	}
	if err := n.ch.Delete(ctx, n.owner, c.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

// TestChartPointCap: a chart stores at most read.max_rows points, and never
// more than 6000 (the chart option contract), whatever read.max_rows is.
func TestChartPointCap(t *testing.T) {
	for _, tc := range []struct {
		maxRows int
		ok, bad float64
		limit   string
	}{
		{3000, 3000, 3001, "at most 3000"},
		{100, 100, 101, "at most 100"},
		{10000, 6000, 6001, "at most 6000"},
	} {
		n := newNative(t, map[string]any{config.KeyReadMaxRows: tc.maxRows})
		ctx := t.Context()
		c := n.create(n.owner).Channel
		if _, err := n.bd.CreateChart(ctx, n.owner, c.DefaultBoard, core.ChartInput{Channel: &c.ID,
			Opts: map[string]any{"d1": "0", "n": tc.ok}}); err != nil {
			t.Errorf("read.max_rows %d, n %v: %v", tc.maxRows, tc.ok, err)
		}
		_, err := n.bd.CreateChart(ctx, n.owner, c.DefaultBoard, core.ChartInput{Channel: &c.ID,
			Opts: map[string]any{"d1": "0", "n": tc.bad}})
		var inv *domain.InvalidError
		if !errors.As(err, &inv) || len(inv.Fields) != 1 || inv.Fields[0].Field != "options/n" ||
			inv.Fields[0].Code != "too_large" || inv.Fields[0].Message != tc.limit {
			t.Errorf("read.max_rows %d, n %v: %v", tc.maxRows, tc.bad, err)
		}
	}
}
