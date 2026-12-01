// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core_test

import (
	"context"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"

	_ "time/tzdata"
)

// Synthetic fixtures (CLEANROOM.md).
const (
	ownerKey = "0a1b2c3d4e5f607182"
	otherKey = "9f8e7d6c5b4a392817"
	adminKey = "admin-key-70003"
	writeKey = "a1b2c3d4e5f60718"
	readKey  = "f0e1d2c3b4a59687"
)

var t0 = time.Date(2026, 11, 30, 3, 0, 5, 120_000_000, time.UTC) // 12:00:05.120 JST

type fixture struct {
	t     *testing.T
	st    *sqlite.DB
	dev   *core.DeviceService
	owner domain.User
	other domain.User
	admin domain.User
}

// newFixture opens a store with three users and channel 70001 (private)
// and 70002 (public), both owned by owner. overrides are runtime settings.
func newFixture(t *testing.T, overrides map[string]any) *fixture {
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
	f := &fixture{t: t, st: st, dev: core.NewDevice(st, core.StaticSettings{S: snap}, nil)}
	mk := func(id int64, key string, role domain.Role) domain.User {
		u, err := st.Users().Create(t.Context(), store.UserCreate{ID: id, Email: key + "@example.invalid", UserKey: key, Role: role, Now: t0})
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	f.owner, f.other, f.admin = mk(70001, ownerKey, ""), mk(70002, otherKey, ""), mk(70003, adminKey, domain.RoleAdmin)
	f.channel(70001, false, nil)
	f.channel(70002, true, nil)
	return f
}

func (f *fixture) channel(id int64, public bool, devkeys []string) {
	f.t.Helper()
	_, _, err := f.st.Channels().Create(f.t.Context(), store.ChannelCreate{ID: id, UserID: f.owner.ID, WriteKey: writeKey, ReadKey: readKey,
		Public: public, DevKeys: devkeys, DefaultBoard: &store.BoardCreate{FirstTime: true, AutoUntouched: true, Now: t0}, Now: t0})
	if err != nil {
		f.t.Fatal(err)
	}
}

// flush writes the rejection counters gathered in memory (SPEC A5).
func (f *fixture) flush() {
	f.t.Helper()
	if err := f.dev.FlushRejected(f.t.Context()); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) patch(id int64, p store.ChannelPatch) {
	f.t.Helper()
	if _, err := f.st.Channels().Update(f.t.Context(), id, p); err != nil {
		f.t.Fatal(err)
	}
}

func ctx(t *testing.T) context.Context { return t.Context() }

func strp(s string) *string { return &s }

func param(raw string) core.Param { return core.Param{Present: true, Raw: raw, Value: raw} }

func point(d1 float64, created core.CreatedInput) core.InPoint {
	p := core.InPoint{Created: created}
	p.D[0], p.Has = d1, 1
	return p
}

func num(v float64) core.CreatedInput { return core.CreatedInput{Kind: core.CreatedNumber, Num: v} }
func text(s string) core.CreatedInput { return core.CreatedInput{Kind: core.CreatedString, Str: s} }
func absent() core.CreatedInput       { return core.CreatedInput{} }
func secs(v float64) core.CreatedInput {
	return core.CreatedInput{Kind: core.CreatedNumber, Num: v, Seconds: true}
}

func (f *fixture) ingest(ch int64, at time.Time, pts ...core.InPoint) core.IngestResult {
	f.t.Helper()
	res, err := f.dev.Ingest(ctx(f.t), core.IngestRequest{Channel: ch, WriteKey: strp(writeKey), Points: pts, Received: at})
	if err != nil {
		f.t.Fatal(err)
	}
	return res
}

// read performs GET /data with the read key and the given selection.
func (f *fixture) read(ch int64, at time.Time, sel map[string]string) []domain.Point {
	f.t.Helper()
	r := core.ReadRequest{Channel: ch, Creds: core.Credentials{ReadKey: param(readKey)}, Received: at}
	for k, v := range sel {
		p := param(v)
		switch k {
		case "date":
			r.Date = p
		case "start":
			r.Start = p
		case "end":
			r.End = p
		case "n":
			r.N = p
		case "skip":
			r.Skip = p
		default:
			f.t.Fatalf("unknown selector %s", k)
		}
	}
	res, err := f.dev.Read(ctx(f.t), r)
	if err != nil || res.Outcome != core.OK {
		f.t.Fatalf("Read(%v) = %v, %v", sel, res.Outcome, err)
	}
	return res.Points
}

func iso(ms int64) string { return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z") }

func createdList(rows []domain.Point) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = iso(r.Created)
	}
	return out
}

func wantCreated(t *testing.T, rows []domain.Point, want ...string) {
	t.Helper()
	got := createdList(rows)
	if len(got) != len(want) {
		t.Fatalf("created = %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("created = %v, want %v", got, want)
		}
	}
}

func mustTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestIngestCreatedForms(t *testing.T) {
	f := newFixture(t, nil)
	cases := []struct {
		name    string
		zone    domain.CreatedZone
		created core.CreatedInput
		want    string
	}{
		{"absent", domain.ZoneAuto, absent(), "2026-11-30T03:00:05.120Z"},
		{"epoch ms", domain.ZoneAuto, num(1764471600000), "2025-11-30T03:00:00.000Z"},
		{"epoch seconds", domain.ZoneAuto, secs(1764471600), "2025-11-30T03:00:00.000Z"},
		{"small integer", domain.ZoneAuto, num(5), "1970-01-01T00:00:00.005Z"},
		{"digit string", domain.ZoneAuto, text("1764471600000"), "2025-11-30T03:00:00.000Z"},
		{"space form is instance zone", domain.ZoneAuto, text("2026-11-30 12:00:00"), "2026-11-30T03:00:00.000Z"},
		{"T form is UTC", domain.ZoneAuto, text("2026-11-30T12:00:00"), "2026-11-30T12:00:00.000Z"},
		{"channel utc", domain.ZoneUTC, text("2026-11-30 12:00:00"), "2026-11-30T12:00:00.000Z"},
		{"channel local", domain.ZoneLocal, text("2026-11-30T12:00:00"), "2026-11-30T03:00:00.000Z"},
		{"offset", domain.ZoneAuto, text("2026-11-30T12:00:00+09:00"), "2026-11-30T03:00:00.000Z"},
		{"padded with spaces", domain.ZoneAuto, text(" 2026-11-30T12:00:00Z "), "2026-11-30T12:00:00.000Z"},
		{"empty string", domain.ZoneAuto, text(""), "2026-11-30T03:00:05.120Z"},
		{"unparseable", domain.ZoneAuto, text("yesterday"), "2026-11-30T03:00:05.120Z"},
		{"boolean", domain.ZoneAuto, core.CreatedInput{Kind: core.CreatedOther}, "2026-11-30T03:00:05.120Z"},
		{"year 10000", domain.ZoneAuto, num(253402300800000), "2026-11-30T03:00:05.120Z"},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ch := int64(71000 + i)
			f.channel(ch, false, nil)
			zone := c.zone
			f.patch(ch, store.ChannelPatch{CreatedZone: &zone})
			if res := f.ingest(ch, t0, point(1, c.created)); res.Outcome != core.OK || res.Stored != 1 {
				t.Fatalf("ingest = %+v", res)
			}
			wantCreated(t, f.read(ch, t0, map[string]string{"n": "1"}), c.want)
		})
	}
	st, _ := f.st.Channels().State(ctx(t), 71000+12)
	if st.BadCreated != 1 {
		t.Fatalf("C9 diagnostics counter = %d, want 1", st.BadCreated)
	}
	st, _ = f.st.Channels().State(ctx(t), 71000+11)
	if st.BadCreated != 0 {
		t.Fatalf("empty created counted as bad: %d", st.BadCreated)
	}
}

func TestIngestZonelessTLocalSetting(t *testing.T) {
	f := newFixture(t, map[string]any{config.KeyCompatZonelessT: "local"})
	f.ingest(70001, t0, point(1, text("2026-11-30T12:00:00")))
	wantCreated(t, f.read(70001, t0, nil), "2026-11-30T03:00:00.000Z")
}

func TestIngestErrorsAndLimits(t *testing.T) {
	f := newFixture(t, nil)
	res, err := f.dev.Ingest(ctx(t), core.IngestRequest{Channel: 79999, WriteKey: strp(writeKey), Received: t0})
	if err != nil || res.Outcome != core.NotFound {
		t.Fatalf("unknown channel = %+v, %v", res, err)
	}
	for _, k := range []*string{nil, strp("0000000000000000"), strp("")} {
		res, err := f.dev.Ingest(ctx(t), core.IngestRequest{Channel: 70001, WriteKey: k, Points: []core.InPoint{point(1, absent())}, Received: t0})
		if err != nil || res.Outcome != core.Forbidden {
			t.Fatalf("key %v = %+v, %v", k, res, err)
		}
	}
	f.flush()
	st, _ := f.st.Channels().State(ctx(t), 70001)
	if st.Rejected["bad_key"] != 3 {
		t.Fatalf("bad_key counter = %v", st.Rejected)
	}
	// Channel limits: interval 5000 ms, cap 3.
	minInt, capN := int64(5000), int64(3)
	f.patch(70001, store.ChannelPatch{MinIntervalMs: &minInt, DailyCap: &capN})
	if res := f.ingest(70001, t0, point(1, num(1)), point(2, num(2))); res.Outcome != core.OK || res.Stored != 2 {
		t.Fatalf("first = %+v", res)
	}
	if res := f.ingest(70001, t0.Add(100*time.Millisecond), point(3, num(3))); res.Outcome != core.TooFast || res.Stored != 0 {
		t.Fatalf("too fast = %+v", res)
	}
	if res := f.ingest(70001, t0.Add(5*time.Second), point(3, num(3)), point(4, num(4))); res.Outcome != core.DailyCap || res.Stored != 1 || res.Dropped != 1 {
		t.Fatalf("cap = %+v", res)
	}
	f.flush()
	st, _ = f.st.Channels().State(ctx(t), 70001)
	if st.Rejected["too_fast"] != 1 || st.Rejected["daily_cap"] != 1 || st.DayCount != 3 {
		t.Fatalf("state = %+v", st)
	}
	// Instance values apply when the channel has no override.
	f2 := newFixture(t, map[string]any{config.KeyIngestDailyCap: 1})
	f2.ingest(70001, t0, point(1, absent()))
	if res := f2.ingest(70001, t0, point(2, absent())); res.Outcome != core.DailyCap {
		t.Fatalf("instance cap = %+v", res)
	}
	zero := int64(0)
	f2.patch(70001, store.ChannelPatch{DailyCap: &zero})
	if res := f2.ingest(70001, t0, point(3, absent())); res.Outcome != core.OK {
		t.Fatalf("channel override 0 (unlimited) = %+v", res)
	}
	// The day counter follows the instance zone: 15:00Z is midnight JST.
	if res := f2.ingest(70002, mustTime("2026-11-30T14:59:59.999Z"), point(1, absent())); res.Outcome != core.OK {
		t.Fatalf("before midnight = %+v", res)
	}
	if res := f2.ingest(70002, mustTime("2026-11-30T15:00:00Z"), point(1, absent())); res.Outcome != core.OK {
		t.Fatalf("after midnight = %+v (counter must reset at 00:00 JST)", res)
	}
}

func TestAnnotate(t *testing.T) {
	f := newFixture(t, nil)
	f.ingest(70001, t0, point(1, text("2026-11-30T02:00:00.000Z")))
	f.ingest(70001, t0, point(2, text("2026-11-30T02:00:00.000Z")))
	annotate := func(created core.CreatedInput, cmnt *string, hide *bool) core.AnnotateResult {
		res, err := f.dev.Annotate(ctx(t), core.AnnotateRequest{Channel: 70001, WriteKey: strp(writeKey), Created: created, Cmnt: cmnt, Hide: hide, Received: t0})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	tr := true
	if res := annotate(text("2026-11-30T02:00:00.000Z"), strp("door"), &tr); res.Outcome != core.OK || !res.Updated {
		t.Fatalf("annotate = %+v", res)
	}
	rows := f.read(70001, t0, map[string]string{"n": "2"})
	if v, _ := rows[1].Value(0); v != 1 || rows[1].Cmnt != "door" || rows[1].Hide != domain.HideTrue || rows[0].Cmnt != "" {
		t.Fatalf("earliest-inserted row not annotated: %+v", rows)
	}
	// The same instant written in another form matches too.
	if res := annotate(num(float64(mustTime("2026-11-30T02:00:00Z").UnixMilli())), strp(""), nil); !res.Updated {
		t.Fatalf("epoch form = %+v", res)
	}
	for _, c := range []core.CreatedInput{absent(), text("nonsense"), text("2026-11-30T02:00:00.001Z")} {
		if res := annotate(c, strp("x"), nil); res.Outcome != core.OK || res.Updated {
			t.Fatalf("no match (%+v) = %+v", c, res)
		}
	}
	res, _ := f.dev.Annotate(ctx(t), core.AnnotateRequest{Channel: 70001, WriteKey: strp("bad"), Created: absent(), Received: t0})
	if res.Outcome != core.Forbidden {
		t.Fatalf("wrong key = %+v", res)
	}
	res, _ = f.dev.Annotate(ctx(t), core.AnnotateRequest{Channel: 79999, WriteKey: strp(writeKey), Created: absent(), Received: t0})
	if res.Outcome != core.NotFound {
		t.Fatalf("unknown channel = %+v", res)
	}
}

// seedEdges stores the four points around the JST day 2026-11-30.
func seedEdges(f *fixture, ch int64) {
	for i, c := range []string{"2026-11-29T14:59:59.999Z", "2026-11-29T15:00:00.000Z", "2026-11-30T14:59:59.999Z", "2026-11-30T15:00:00.000Z"} {
		f.ingest(ch, t0, point(float64(i+1), text(c)))
	}
}

func TestReadSelection(t *testing.T) {
	f := newFixture(t, nil)
	seedEdges(f, 70001)
	now := t0 // 2026-11-30T03:00:05.120Z
	day := []string{"2026-11-30T14:59:59.999Z", "2026-11-29T15:00:00.000Z"}
	cases := []struct {
		name string
		sel  map[string]string
		want []string
	}{
		{"date", map[string]string{"date": "2026-11-30"}, day},
		{"date unpadded", map[string]string{"date": "2026-12-1"}, []string{"2026-11-30T15:00:00.000Z"}},
		{"date ignores n and skip", map[string]string{"date": "2026-11-30", "n": "1", "skip": "1"}, day},
		{"date beats range", map[string]string{"date": "2026-12-01", "start": "2026-11-29T00:00:00Z", "end": "2026-12-02T00:00:00Z", "n": "1"}, []string{"2026-11-30T15:00:00.000Z"}},
		{"unparseable date falls through", map[string]string{"date": "x", "n": "1"}, []string{"2026-11-30T15:00:00.000Z"}},
		{"range inclusive", map[string]string{"start": "2026-11-29T15:00:00.000Z", "end": "2026-11-30T14:59:59.999Z"}, day},
		{"range space form is JST", map[string]string{"start": "2026-11-30 00:00:00", "end": "2026-11-30 23:59:59.999"}, day},
		{"range T form is UTC", map[string]string{"start": "2026-11-29T15:00:00", "end": "2026-11-30T14:59:59.999"}, day},
		{"range with decoded + offset", map[string]string{"start": "2026-11-30T00:00:00 09:00", "end": "2026-11-30T23:59:59.999 09:00"}, day},
		{"range epoch ms", map[string]string{"start": "1795964400000", "end": "1796050799999"}, day},
		{"range ignores n", map[string]string{"start": "2026-11-29T15:00:00.000Z", "end": "2026-11-30T14:59:59.999Z", "n": "1"}, day},
		{"days n=1", map[string]string{"start": "2026-11-30", "n": "1"}, day},
		{"days without n", map[string]string{"start": "2026-11-30"}, day},
		{"days n=2", map[string]string{"start": "2026-11-30", "n": "2"}, []string{"2026-11-30T15:00:00.000Z", "2026-11-30T14:59:59.999Z", "2026-11-29T15:00:00.000Z"}},
		{"days n=0 is one day", map[string]string{"start": "2026-11-30", "n": "0"}, day},
		{"open start ends now", map[string]string{"start": "2026-11-29T15:00:00.000Z"}, []string{"2026-11-29T15:00:00.000Z"}},
		{"open end", map[string]string{"end": "2026-11-29T15:00:00.000Z"}, []string{"2026-11-29T15:00:00.000Z", "2026-11-29T14:59:59.999Z"}},
		{"open range with n", map[string]string{"end": "2026-12-31T00:00:00Z", "n": "1"}, []string{"2026-11-30T15:00:00.000Z"}},
		{"latest", map[string]string{"n": "2", "skip": "1"}, []string{"2026-11-30T14:59:59.999Z", "2026-11-29T15:00:00.000Z"}},
		{"negative skip", map[string]string{"n": "1", "skip": "-3"}, []string{"2026-11-30T15:00:00.000Z"}},
		{"n=0 is the cap", map[string]string{"n": "0"}, []string{"2026-11-30T15:00:00.000Z", "2026-11-30T14:59:59.999Z", "2026-11-29T15:00:00.000Z", "2026-11-29T14:59:59.999Z"}},
		{"n=-1 is the cap", map[string]string{"n": "-1"}, []string{"2026-11-30T15:00:00.000Z", "2026-11-30T14:59:59.999Z", "2026-11-29T15:00:00.000Z", "2026-11-29T14:59:59.999Z"}},
		{"n=abc is the cap", map[string]string{"n": "abc"}, []string{"2026-11-30T15:00:00.000Z", "2026-11-30T14:59:59.999Z", "2026-11-29T15:00:00.000Z", "2026-11-29T14:59:59.999Z"}},
		{"no selector", nil, []string{"2026-11-30T15:00:00.000Z", "2026-11-30T14:59:59.999Z", "2026-11-29T15:00:00.000Z", "2026-11-29T14:59:59.999Z"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { wantCreated(t, f.read(70001, now, c.sel), c.want...) })
	}
	// The channel zone applies to start/end but never to date.
	utc := domain.ZoneUTC
	f.patch(70001, store.ChannelPatch{CreatedZone: &utc})
	wantCreated(t, f.read(70001, now, map[string]string{"start": "2026-11-29 15:00:00", "end": "2026-11-30 14:59:59.999"}), day...)
	wantCreated(t, f.read(70001, now, map[string]string{"date": "2026-11-30"}), day...)
}

func TestReadRowCaps(t *testing.T) {
	f := newFixture(t, map[string]any{config.KeyReadMaxRows: 3, config.KeyReadMaxRowsRange: 4})
	var pts []core.InPoint
	for i := 0; i < 6; i++ {
		pts = append(pts, point(float64(i), num(float64(1000+i))))
	}
	f.ingest(70001, t0, pts...)
	if rows := f.read(70001, t0, map[string]string{"n": "6000"}); len(rows) != 3 || rows[0].Created != 1005 {
		t.Fatalf("n over the cap: %v", createdList(rows))
	}
	if rows := f.read(70001, t0, nil); len(rows) != 3 {
		t.Fatalf("no selector: %d rows", len(rows))
	}
	if rows := f.read(70001, t0, map[string]string{"start": "0", "end": "999999"}); len(rows) != 4 || rows[0].Created != 1005 {
		t.Fatalf("range keeps the newest max_rows_range rows: %v", createdList(rows))
	}
}

func TestReadAuthorisation(t *testing.T) {
	f := newFixture(t, nil)
	f.ingest(70001, t0, point(1, absent()))
	call := func(ch int64, rk, uk *core.Param) (core.Outcome, bool) {
		t.Helper()
		var c core.Credentials
		if rk != nil {
			c.ReadKey = *rk
		}
		if uk != nil {
			c.UserKey = *uk
		}
		res, err := f.dev.ChannelProps(ctx(t), core.PropsRequest{Channel: ch, Creds: c, Received: t0})
		if err != nil {
			t.Fatal(err)
		}
		rr, err := f.dev.Read(ctx(t), core.ReadRequest{Channel: ch, Creds: c, Received: t0})
		if err != nil || rr.Outcome != res.Outcome {
			t.Fatalf("Read outcome %v differs from props %v (%v)", rr.Outcome, res.Outcome, err)
		}
		return res.Outcome, res.Owner
	}
	p := func(raw, value string) *core.Param { return &core.Param{Present: true, Raw: raw, Value: value} }
	pr := func(raw string) *core.Param { return p(raw, raw) }
	cases := []struct {
		name   string
		ch     int64
		rk, uk *core.Param
		out    core.Outcome
		owner  bool
	}{
		{"read key", 70001, pr(readKey), nil, core.OK, false},
		{"read key decoded", 70001, p("%66"+readKey[1:], readKey), nil, core.OK, false},
		{"owner key", 70001, nil, pr(ownerKey), core.OK, true},
		{"owner key with a wrong read key", 70001, pr("0000000000000000"), pr(ownerKey), core.OK, true},
		{"admin key", 70001, nil, pr(adminKey), core.OK, true},
		{"read key with a foreign user key", 70001, pr(readKey), pr(otherKey), core.OK, false},
		{"foreign user key", 70001, nil, pr(otherKey), core.Forbidden, false},
		{"both wrong", 70001, pr("0000000000000000"), pr("000000000000000000"), core.Forbidden, false},
		{"no key", 70001, nil, nil, core.Forbidden, false},
		{"empty read key", 70001, pr(""), nil, core.Forbidden, false},
		{"public without key", 70002, nil, nil, core.OK, false},
		{"public with empty read key", 70002, pr(""), nil, core.OK, false},
		{"unknown channel", 79999, pr(readKey), nil, core.NotFound, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, owner := call(c.ch, c.rk, c.uk)
			if out != c.out || owner != c.owner {
				t.Fatalf("outcome %v owner %v, want %v %v", out, owner, c.out, c.owner)
			}
		})
	}
	// A disabled account's key is no credential.
	disabled := domain.UserDisabled
	if _, err := f.st.Users().Update(ctx(t), f.owner.ID, store.UserPatch{State: &disabled}); err != nil {
		t.Fatal(err)
	}
	if out, _ := call(70001, nil, pr(ownerKey)); out != core.Forbidden {
		t.Fatalf("disabled owner = %v", out)
	}
}

func TestReadBoardConditions(t *testing.T) {
	f := newFixture(t, nil)
	b, err := f.st.Boards().Create(ctx(t), store.BoardCreate{UserID: f.owner.ID, Now: t0})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.Boards().CreateChart(ctx(t), store.ChartCreate{BoardID: b.ID, UserID: f.owner.ID, Channel: 70001, InfoType: domain.InfoData, Now: t0}); err != nil {
		t.Fatal(err)
	}
	token := "c3d4e5f607182930"
	read := func(f *fixture, rk string) core.Outcome {
		res, err := f.dev.Read(ctx(t), core.ReadRequest{Channel: 70001, Creds: core.Credentials{ReadKey: param(rk)}, Received: t0})
		if err != nil {
			t.Fatal(err)
		}
		return res.Outcome
	}
	vis := domain.VisibilityPrivate
	if _, err := f.st.Boards().Update(ctx(t), b.ID, store.BoardPatch{Visibility: &vis, ViewToken: &token}); err != nil {
		t.Fatal(err)
	}
	if out := read(f, token); out != core.Forbidden {
		t.Fatalf("view token of a private board = %v", out)
	}
	vis = domain.VisibilityPublic
	if _, err := f.st.Boards().Update(ctx(t), b.ID, store.BoardPatch{Visibility: &vis}); err != nil {
		t.Fatal(err)
	}
	if out := read(f, token); out != core.OK {
		t.Fatalf("view token of a public board = %v", out)
	}
	if out := read(f, ""); out != core.Forbidden {
		t.Fatalf("no key while the option is off = %v", out)
	}
	// The same store seen with the compat option on, and with public boards off.
	on, _ := config.NewSnapshot(map[string]any{config.KeyCompatPublicBoardChannel: true})
	if out := read(&fixture{t: t, st: f.st, dev: core.NewDevice(f.st, core.StaticSettings{S: on}, nil)}, ""); out != core.OK {
		t.Fatalf("compat.public_board_implies_public_channel = %v", out)
	}
	off, _ := config.NewSnapshot(map[string]any{config.KeyPublicBoards: false})
	if out := read(&fixture{t: t, st: f.st, dev: core.NewDevice(f.st, core.StaticSettings{S: off}, nil)}, token); out != core.Forbidden {
		t.Fatalf("view token with public.boards off = %v", out)
	}
}

func TestChannelPropsView(t *testing.T) {
	f := newFixture(t, nil)
	f.ingest(70001, t0, point(21.5, absent()), point(22, absent()))
	if _, err := f.st.Monitors().PutAlive(ctx(t), 70001, store.MonitorSpec{AliveMinutes: 10, Now: t0}); err != nil {
		t.Fatal(err)
	}
	props := func(rk, uk string, at time.Time) core.PropsResult {
		res, err := f.dev.ChannelProps(ctx(t), core.PropsRequest{Channel: 70001, Creds: core.Credentials{ReadKey: param(rk), UserKey: param(uk)}, Received: at})
		if err != nil || res.Outcome != core.OK {
			t.Fatalf("props = %+v, %v", res, err)
		}
		return res
	}
	res := props("", ownerKey, t0)
	v := res.View
	if !res.Owner || v.DataPerDay != 2 || v.State.LastPost != t0.UnixMilli() || v.State.LastPoint == nil || v.Alive == nil || v.DataRules == nil || v.Channel.DefaultBoard == 0 {
		t.Fatalf("owner view = %+v", v)
	}
	if pub := props(readKey, "", t0); pub.Owner || pub.View.Alive != nil {
		t.Fatalf("public view carries monitors: %+v", pub.View)
	}
	// The next instance-zone day reads 0 without any write.
	if next := props(readKey, "", mustTime("2026-11-30T15:00:00Z")); next.View.DataPerDay != 0 || next.View.State.DayCount != 2 {
		t.Fatalf("dataperday on the next day = %d", next.View.DataPerDay)
	}
}

func TestListAndLookup(t *testing.T) {
	f := newFixture(t, nil)
	f.channel(70005, false, []string{"AA:BB:CC:DD:EE:01", "ab+c%d"})
	if _, _, err := f.st.Channels().Create(ctx(t), store.ChannelCreate{ID: 70009, UserID: f.other.ID, WriteKey: "c3d4e5f607182930", ReadKey: "d2c3b4a596877869",
		DevKeys: []string{"AA:BB:CC:DD:EE:02"}, Now: t0}); err != nil {
		t.Fatal(err)
	}
	list, err := f.dev.ListChannels(ctx(t), core.ListRequest{UserKey: param(ownerKey), Received: t0})
	if err != nil || list.Outcome != core.OK || len(list.Channels) != 3 || list.Channels[0].Channel.ID != 70001 || list.Channels[2].Channel.ID != 70005 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	for _, uk := range []core.Param{{}, param(""), param("000000000000000000")} {
		if res, _ := f.dev.ListChannels(ctx(t), core.ListRequest{UserKey: uk, Received: t0}); res.Outcome != core.Forbidden {
			t.Fatalf("list with %+v = %v", uk, res.Outcome)
		}
	}
	lookup := func(uk string, dk core.Param) core.LookupResult {
		res, err := f.dev.LookupDevice(ctx(t), core.LookupRequest{UserKey: param(uk), DevKey: dk, Received: t0})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	for name, dk := range map[string]core.Param{
		"raw":              param("AA:BB:CC:DD:EE:01"),
		"decoded":          {Present: true, Raw: "AA%3ABB%3ACC%3ADD%3AEE%3A01", Value: "AA:BB:CC:DD:EE:01"},
		"case-insensitive": param("aa:bb:cc:dd:ee:01"),
		"plus and percent": {Present: true, Raw: "ab+c%d", Value: "ab+c%d"},
	} {
		if res := lookup(ownerKey, dk); res.Outcome != core.OK || res.View.Channel.ID != 70005 || res.View.Channel.WriteKey != writeKey {
			t.Fatalf("%s: %+v", name, res)
		}
	}
	if res := lookup(ownerKey, param("AA:BB:CC:DD:EE:02")); res.Outcome != core.NotFound {
		t.Fatalf("device key of another user = %v", res.Outcome)
	}
	if res := lookup(ownerKey, param("")); res.Outcome != core.NotFound {
		t.Fatalf("empty device key = %v", res.Outcome)
	}
	if res := lookup("000000000000000000", param("AA:BB:CC:DD:EE:01")); res.Outcome != core.Forbidden {
		t.Fatalf("unknown user key = %v", res.Outcome)
	}
}

func TestDeleteData(t *testing.T) {
	f := newFixture(t, nil)
	f.ingest(70001, t0, point(1, absent()), point(2, absent()))
	del := func(ch int64, uk core.Param) core.DeleteResult {
		res, err := f.dev.DeleteData(ctx(t), core.DeleteRequest{Channel: ch, UserKey: uk, Received: t0})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	for _, uk := range []core.Param{{}, param("000000000000000000"), param(otherKey)} {
		if res := del(70001, uk); res.Outcome != core.Forbidden {
			t.Fatalf("delete with %+v = %v", uk, res.Outcome)
		}
	}
	if res := del(79999, param(ownerKey)); res.Outcome != core.NotFound {
		t.Fatalf("unknown channel = %v", res.Outcome)
	}
	if res := del(70001, param(ownerKey)); res.Outcome != core.OK || res.Deleted != 2 {
		t.Fatalf("owner delete = %+v", res)
	}
	f.ingest(70001, t0, point(3, absent()))
	if res := del(70001, param(adminKey)); res.Outcome != core.OK || res.Deleted != 1 {
		t.Fatalf("admin delete = %+v", res)
	}
	st, _ := f.st.Channels().State(ctx(t), 70001)
	if st.DayCount != 3 || st.LastPost != t0.UnixMilli() || st.LastPoint != nil {
		t.Fatalf("state after delete = %+v", st)
	}
	f.dev.NoteRejected(ctx(t), 70001, "too_large", "192.0.2.1")
	f.dev.NoteRejected(ctx(t), 79999, "too_large", "192.0.2.1")
	f.flush()
	if st, _ := f.st.Channels().State(ctx(t), 70001); st.Rejected["too_large"] != 1 {
		t.Fatalf("NoteRejected: %v", st.Rejected)
	}
}

// TestRejectionsCountedInMemory: rejected requests of every reason cost no
// store write; their counts reach the channels' diagnostics in one write
// per flush (SPEC A5). The minimum interval and the daily cap reject on the
// committed state without queueing an ingest write.
func TestRejectionsCountedInMemory(t *testing.T) {
	f := newFixture(t, nil)
	minInt, capN := int64(60_000), int64(1)
	f.patch(70001, store.ChannelPatch{MinIntervalMs: &minInt})
	f.patch(70002, store.ChannelPatch{DailyCap: &capN})
	f.ingest(70001, t0, point(1, absent()))
	f.ingest(70002, t0, point(1, absent()))
	before := f.st.WriteOps()
	const rounds = 200 // x 5 reasons = 1000 rejected requests
	for i := 0; i < rounds; i++ {
		at := t0.Add(time.Duration(i) * time.Millisecond)
		res, err := f.dev.Ingest(ctx(t), core.IngestRequest{Channel: 70001, WriteKey: strp("0000000000000000"), Points: []core.InPoint{point(2, absent())}, Received: at})
		if err != nil || res.Outcome != core.Forbidden {
			t.Fatalf("wrong key = %+v, %v", res, err)
		}
		if res := f.ingest(70001, at, point(2, absent())); res.Outcome != core.TooFast {
			t.Fatalf("too fast = %+v", res)
		}
		if res := f.ingest(70002, at, point(2, absent())); res.Outcome != core.DailyCap || res.Stored != 0 || res.Dropped != 1 {
			t.Fatalf("daily cap = %+v", res)
		}
		f.dev.NoteRejected(ctx(t), 70002, "too_large", "192.0.2.1")
		f.dev.NoteRejected(ctx(t), 70002, "bad_json", "192.0.2.1")
		f.dev.NoteRejected(ctx(t), 79999, "bad_json", "192.0.2.1") // unknown channel: not counted
	}
	if got := f.st.WriteOps() - before; got != 0 {
		t.Fatalf("%d rejected requests queued %d store writes, want 0", 5*rounds, got)
	}
	f.flush()
	if got := f.st.WriteOps() - before; got != 1 {
		t.Fatalf("flush queued %d store writes, want 1", got)
	}
	f.flush() // nothing pending: no write
	if got := f.st.WriteOps() - before; got != 1 {
		t.Fatalf("empty flush queued a write (%d)", got)
	}
	st1, _ := f.st.Channels().State(ctx(t), 70001)
	st2, _ := f.st.Channels().State(ctx(t), 70002)
	if st1.Rejected["bad_key"] != rounds || st1.Rejected["too_fast"] != rounds || len(st1.Rejected) != 2 {
		t.Fatalf("channel 70001 counters = %v", st1.Rejected)
	}
	if st2.Rejected["daily_cap"] != rounds || st2.Rejected["too_large"] != rounds || st2.Rejected["bad_json"] != rounds || len(st2.Rejected) != 3 {
		t.Fatalf("channel 70002 counters = %v", st2.Rejected)
	}
	if st1.DayCount != 1 || st2.DayCount != 1 || st1.LastPost != t0.UnixMilli() {
		t.Fatalf("state changed by rejected requests: %+v %+v", st1, st2)
	}
	// Outside the interval and with room under the cap, Points.Ingest
	// decides as before.
	if res := f.ingest(70001, t0.Add(time.Minute), point(3, absent())); res.Outcome != core.OK || res.Stored != 1 {
		t.Fatalf("after the interval = %+v", res)
	}
	if res := f.ingest(70002, t0, point(3, absent())); res.Outcome != core.DailyCap {
		t.Fatalf("cap still reached = %+v", res)
	}
	// An empty request on a capped channel is answered 200 (nothing to drop).
	if res := f.ingest(70002, t0); res.Outcome != core.OK {
		t.Fatalf("empty request on a capped channel = %+v", res)
	}
	// A request with an unparseable created goes to Points.Ingest, which
	// rejects it for the cap and still counts the bad created value (C9).
	if res := f.ingest(70002, t0, point(4, text("not a time"))); res.Outcome != core.DailyCap || res.Dropped != 1 {
		t.Fatalf("cap with a bad created = %+v", res)
	}
	if st, _ := f.st.Channels().State(ctx(t), 70002); st.BadCreated != st2.BadCreated+1 {
		t.Fatalf("bad created counter = %d, want %d", st.BadCreated, st2.BadCreated+1)
	}
	// The next instance-zone day starts a new count.
	if res := f.ingest(70002, t0.Add(24*time.Hour), point(5, absent())); res.Outcome != core.OK || res.Stored != 1 {
		t.Fatalf("next day = %+v", res)
	}
}

// TestGalleryScore: an accepted ingest raises the score of the boards that
// chart the channel to the arrival time in epoch seconds, at most once per
// core.ScoreInterval of arrival time (SPEC 4.9, C-20); rejected requests
// do not.
func TestGalleryScore(t *testing.T) {
	f := newFixture(t, nil)
	b, err := f.st.Boards().Create(ctx(t), store.BoardCreate{UserID: f.owner.ID, Name: "gallery", Now: t0})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.Boards().CreateChart(ctx(t), store.ChartCreate{BoardID: b.ID, UserID: f.owner.ID, Channel: 70001, InfoType: domain.InfoData, Now: t0}); err != nil {
		t.Fatal(err)
	}
	score := func() int64 {
		t.Helper()
		got, err := f.st.Boards().Get(ctx(t), b.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got.Score
	}
	if _, err := f.dev.Ingest(ctx(t), core.IngestRequest{Channel: 70001, WriteKey: strp("0000000000000000"), Points: []core.InPoint{point(1, absent())}, Received: t0}); err != nil {
		t.Fatal(err)
	}
	f.ingest(70001, t0) // accepted, but nothing stored
	if got := score(); got != 0 {
		t.Fatalf("score after requests that stored nothing = %d", got)
	}
	f.ingest(70001, t0, point(1, absent()))
	if got := score(); got != t0.Unix() {
		t.Fatalf("score = %d, want %d", got, t0.Unix())
	}
	before := f.st.WriteOps()
	f.ingest(70001, t0.Add(30*time.Second), point(2, absent()))
	if got := score(); got != t0.Unix() || f.st.WriteOps()-before != 1 {
		t.Fatalf("within the interval: score %d, %d writes (want the ingest only)", got, f.st.WriteOps()-before)
	}
	later := t0.Add(core.ScoreInterval)
	f.ingest(70001, later, point(3, absent()))
	if got := score(); got != later.Unix() {
		t.Fatalf("score after the interval = %d, want %d", got, later.Unix())
	}
}
