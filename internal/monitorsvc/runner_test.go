// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package monitorsvc_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/monitorsvc"
	"github.com/shunnag/tomoshibi/internal/notify"
	"github.com/shunnag/tomoshibi/internal/store"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

var t0 = time.Date(2026, 11, 30, 3, 0, 0, 0, time.UTC)

type fixture struct {
	t      *testing.T
	st     *sqlite.DB
	clock  *core.FakeClock
	runner *monitorsvc.Runner
	svc    *monitorsvc.Service
	owner  domain.Actor
	ch     int64
	target int64

	mu     sync.Mutex
	events []notify.Event
	fail   error
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	st, err := sqlite.Open(t.Context(), sqlite.Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	f := &fixture{t: t, st: st, clock: core.NewFakeClock(t0)}
	settings := core.StaticSettings{S: config.Defaults()}
	f.runner = monitorsvc.NewRunner(st, settings, f.clock, nil)
	f.runner.Enqueue = func(_ context.Context, target int64, e notify.Event) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.fail != nil {
			return f.fail
		}
		if target != f.target {
			t.Errorf("event for target %d", target)
		}
		f.events = append(f.events, e)
		return nil
	}
	t.Cleanup(f.runner.Stop)
	f.svc = monitorsvc.NewService(st, settings, f.clock, nil, f.runner)
	ctx := t.Context()
	u, err := st.Users().Create(ctx, store.UserCreate{Email: "o@example.invalid", Role: domain.RoleMember, State: domain.UserActive, Locale: "ja", Now: t0})
	if err != nil {
		t.Fatal(err)
	}
	f.owner = domain.Actor{UserID: u.ID, Role: domain.RoleMember, Session: domain.SessionFull}
	c, _, err := st.Channels().Create(ctx, store.ChannelCreate{UserID: u.ID, WriteKey: "test-write-key-1", ReadKey: "test-read-key-01", Name: "温室", Now: t0})
	if err != nil {
		t.Fatal(err)
	}
	f.ch = c.ID
	tg, err := st.Notify().CreateTarget(ctx, store.TargetCreate{UserID: u.ID, Service: domain.ServiceSlack, ParamEnc: []byte{1}, Now: t0})
	if err != nil {
		t.Fatal(err)
	}
	f.target = tg.ID
	return f
}

func (f *fixture) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.events)
}

// ingest stores points as an accepted ingest request and evaluates.
func (f *fixture) ingest(points ...domain.Point) {
	f.t.Helper()
	f.clock.Advance(time.Second)
	now := f.clock.Now()
	for i := range points {
		if points[i].Created == 0 {
			points[i].Created = now.UnixMilli()
		}
	}
	if _, err := f.st.Points().Ingest(f.t.Context(), store.IngestBatch{Channel: f.ch, Points: points, Now: now.UnixMilli(), Day: "2026-11-30"}); err != nil {
		f.t.Fatal(err)
	}
	if err := f.runner.Evaluate(f.t.Context(), f.ch); err != nil {
		f.t.Fatal(err)
	}
}

func d1(v float64) domain.Point {
	var p domain.Point
	p.SetValue(0, v)
	return p
}

func raw(s string) []byte { return []byte(s) }

func TestDataMonitorFiresOnEnteringAndRearms(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	_, err := f.svc.AddDataRule(ctx, f.owner, f.ch, monitorsvc.Input{Field: raw(`"d1"`), Num: raw(`"2"`), Calc: raw(`"avg"`),
		Eval: raw(`"gt"`), Val1: raw(`"25"`), Notify: raw(`"` + itoa(f.target) + `"`), Active: raw(`"true"`)})
	if err != nil {
		t.Fatal(err)
	}
	f.ingest(d1(20))
	f.ingest(d1(40)) // avg 30: fires
	f.ingest(d1(50)) // still above: no second event
	hidden := d1(-1000)
	hidden.Hide = domain.HideTrue
	f.ingest(hidden) // hidden points are left out
	if f.count() != 1 {
		t.Fatalf("events %d", f.count())
	}
	e := f.events[0]
	if e.Kind != "data" || e.Channel != f.ch || !strings.Contains(e.Message, "温室") || !strings.Contains(e.Message, "平均") || !strings.Contains(e.Message, "30") {
		t.Fatalf("event %+v", e)
	}
	f.ingest(d1(1)) // avg 25.5: still above
	f.ingest(d1(1)) // avg 1: clears
	f.ingest(d1(99), d1(99))
	if f.count() != 2 {
		t.Fatalf("events after re-arm %d", f.count())
	}
	// A switched-off rule does nothing.
	if _, err := f.svc.UpdateDataRule(ctx, f.owner, f.ch, 0, monitorsvc.Input{Active: raw("false")}); err != nil {
		t.Fatal(err)
	}
	f.ingest(d1(1))
	f.ingest(d1(99), d1(99))
	if f.count() != 2 {
		t.Fatalf("events while off %d", f.count())
	}
}

func TestDataMonitorInputTyping(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	for _, tc := range []struct {
		in    monitorsvc.Input
		field string
	}{
		{monitorsvc.Input{Field: raw(`"d9"`), Num: raw("1"), Calc: raw(`"min"`), Eval: raw(`"lt"`), Val1: raw("1")}, "field"},
		{monitorsvc.Input{Field: raw(`"d1"`), Num: raw("11"), Calc: raw(`"min"`), Eval: raw(`"lt"`), Val1: raw("1")}, "num"},
		{monitorsvc.Input{Field: raw(`"d1"`), Num: raw("1"), Calc: raw(`"median"`), Eval: raw(`"lt"`), Val1: raw("1")}, "calc"},
		{monitorsvc.Input{Field: raw(`"d1"`), Num: raw("1"), Calc: raw(`"min"`), Eval: raw(`"lt"`), Val1: raw(`"x"`)}, "val1"},
		{monitorsvc.Input{Field: raw(`"d1"`), Num: raw("1"), Calc: raw(`"min"`), Eval: raw(`"out"`), Val1: raw("1")}, "val2"},
		{monitorsvc.Input{Field: raw(`"d1"`), Num: raw("1"), Calc: raw(`"min"`), Eval: raw(`"lt"`)}, "val1"},
		{monitorsvc.Input{Field: raw(`"d1"`), Num: raw("1"), Calc: raw(`"min"`), Eval: raw(`"lt"`), Val1: raw("1"), Notify: raw("999")}, "notify"},
	} {
		_, err := f.svc.AddDataRule(ctx, f.owner, f.ch, tc.in)
		var inv *domain.InvalidError
		if !errors.As(err, &inv) || inv.Fields[0].Field != tc.field {
			t.Errorf("%+v: %v, want a %s error", tc.in, err, tc.field)
		}
	}
	m, err := f.svc.AddDataRule(ctx, f.owner, f.ch, monitorsvc.Input{Field: raw(`"d2"`), Num: raw(`"3"`), Calc: raw(`"sum"`),
		Eval: raw(`"in"`), Val1: raw(`"1.5"`), Val2: raw("2e1"), Notify: raw(`""`)})
	if err != nil || m.Rule.Num != 3 || m.Rule.Val1 != 1.5 || m.Rule.Val2 != 20 || m.NotifyID != 0 || m.Active {
		t.Fatalf("typed rule %+v %v", m, err)
	}
	other := domain.Actor{UserID: 99, Role: domain.RoleMember, Session: domain.SessionFull}
	if _, err := f.svc.DataRules(ctx, other, f.ch); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("another user's channel: %v", err)
	}
}

func TestReceiveMonitorFiresOnceAndRearms(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	v, err := f.svc.PutAlive(ctx, f.owner, f.ch, monitorsvc.Input{Minutes: raw(`"15"`), Notify: raw(itoa(f.target)), Active: raw("true")})
	if err != nil || v.Monitor.AliveMinutes != 15 || !v.Monitor.Active || v.Monitor.ArmedAt == nil {
		t.Fatalf("put %+v %v", v, err)
	}
	// Never posted: measured from the switch-on.
	f.clock.Advance(14 * time.Minute)
	if wait := f.runner.Tick(ctx); wait != 30*time.Second || f.count() != 0 {
		t.Fatalf("a minute before the interval: wait %v, %d events", wait, f.count())
	}
	f.clock.Advance(50 * time.Second)
	if wait := f.runner.Tick(ctx); wait != 10*time.Second || f.count() != 0 {
		t.Fatalf("ten seconds before the interval: wait %v, %d events", wait, f.count())
	}
	f.clock.Advance(11 * time.Second)
	f.runner.Tick(ctx)
	f.runner.Tick(ctx)
	if f.count() != 1 || !strings.Contains(f.events[0].Message, "15 分間") {
		t.Fatalf("events %+v", f.events)
	}
	// Data re-arms; the interval then counts from the arrival.
	f.ingest(d1(1))
	m, _ := f.st.Monitors().Alive(ctx, f.ch)
	if m.Notified {
		t.Fatal("still latched after data")
	}
	f.clock.Advance(16 * time.Minute)
	f.runner.Tick(ctx)
	if f.count() != 2 {
		t.Fatalf("events after the second silence %d", f.count())
	}
	// Editing keeps the switch and resets the latch.
	v, err = f.svc.PutAlive(ctx, f.owner, f.ch, monitorsvc.Input{Minutes: raw("30")})
	if err != nil || !v.Monitor.Active || v.Monitor.Notified || v.Monitor.AliveMinutes != 30 {
		t.Fatalf("edit %+v %v", v.Monitor, err)
	}
	if _, err := f.svc.PutAlive(ctx, f.owner, f.ch, monitorsvc.Input{Minutes: raw("10081")}); err == nil {
		t.Fatal("interval above 10080 accepted")
	}
}

func TestFailedEnqueueKeepsTheLatchOpen(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	if _, err := f.svc.PutAlive(ctx, f.owner, f.ch, monitorsvc.Input{Minutes: raw("1"), Notify: raw(itoa(f.target)), Active: raw("true")}); err != nil {
		t.Fatal(err)
	}
	f.fail = errors.New("outbox unavailable")
	f.clock.Advance(2 * time.Minute)
	f.runner.Tick(ctx)
	if m, _ := f.st.Monitors().Alive(ctx, f.ch); m.Notified {
		t.Fatal("latched without a queued notification")
	}
	f.fail = nil
	f.runner.Tick(ctx)
	if m, _ := f.st.Monitors().Alive(ctx, f.ch); !m.Notified || f.count() != 1 {
		t.Fatalf("retry: notified %v, %d events", m.Notified, f.count())
	}
}

func TestAfterIngestIsBounded(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	release := make(chan struct{})
	f.runner.Enqueue = func(context.Context, int64, notify.Event) error {
		<-release
		return nil
	}
	f.runner.EvalBound = 50 * time.Millisecond
	if _, err := f.svc.AddDataRule(ctx, f.owner, f.ch, monitorsvc.Input{Field: raw(`"d1"`), Num: raw("1"), Calc: raw(`"max"`),
		Eval: raw(`"ge"`), Val1: raw("0"), Notify: raw(itoa(f.target)), Active: raw("true")}); err != nil {
		t.Fatal(err)
	}
	now := f.clock.Now()
	if _, err := f.st.Points().Ingest(ctx, store.IngestBatch{Channel: f.ch, Points: []domain.Point{d1(5)}, Now: now.UnixMilli(), Day: "2026-11-30"}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	f.runner.AfterIngest(ctx, f.ch)
	if d := time.Since(start); d > time.Second {
		t.Fatalf("AfterIngest waited %v", d)
	}
	close(release)
	f.runner.Stop() // waits for the evaluation
	if m, _ := f.st.Monitors().DataRules(ctx, f.ch); !m[0].Notified {
		t.Fatal("the evaluation did not finish")
	}
}

func itoa(n int64) string {
	b := []byte{}
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
