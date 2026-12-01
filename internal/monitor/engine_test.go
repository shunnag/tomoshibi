// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package monitor

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/notify"
)

func point(created, seq int64, value float64) domain.Point {
	p := domain.Point{Channel: 7, Created: created, Seq: seq}
	p.SetValue(7, value)
	return p
}

func TestAggregate(t *testing.T) {
	hidden := point(100, 4, 100)
	hidden.Hide = domain.HideTrue
	missing := domain.Point{Channel: 7, Created: 101}
	missing.SetValue(0, 100)
	older := point(8, 1, 12)
	older.Received = 500 // Backfilled; arrival is irrelevant.
	latest := point(10, 5, -2)
	latest.Hide = domain.HideFalse
	rows := []domain.Point{point(9, 2, 0), older, hidden, latest, missing, point(9, 3, 4)}
	for _, tc := range []struct {
		calc string
		n    int
		want float64
	}{
		{"min", 2, -2}, {"max", 2, 4}, {"sum", 2, 2}, {"avg", 2, 1}, {"max", 1, -2}, {"avg", 10, 3.5},
	} {
		r := domain.DataRule{Field: "d8", Num: tc.n, Calc: tc.calc, Eval: "gt"}
		if got, ok := Aggregate(r, rows); !ok || got != tc.want {
			t.Errorf("%s/%d: %g, %v; want %g", tc.calc, tc.n, got, ok, tc.want)
		}
	}
	r := domain.DataRule{Field: "d8", Num: 2, Calc: "avg", Eval: "gt"}
	if _, ok := Aggregate(r, []domain.Point{hidden, missing}); ok {
		t.Error("aggregate without visible field")
	}
	if got, ok := Aggregate(r, []domain.Point{point(0, 1, math.MaxFloat64), point(0, 2, math.MaxFloat64)}); !ok || got != math.MaxFloat64 {
		t.Error("overflow computing finite mean", got)
	}
}

func TestComparisons(t *testing.T) {
	for _, tc := range []struct {
		op      string
		matches [5]bool
	}{
		{"lt", [5]bool{true, false, false, false, false}}, {"le", [5]bool{true, true, false, false, false}},
		{"gt", [5]bool{false, false, true, true, true}}, {"ge", [5]bool{false, true, true, true, true}},
		{"eq", [5]bool{false, true, false, false, false}}, {"ne", [5]bool{true, false, true, true, true}},
		{"in", [5]bool{false, false, true, false, false}}, {"out", [5]bool{true, false, false, false, true}},
	} {
		for i, want := range tc.matches {
			r := domain.DataRule{Eval: tc.op, Val1: 1, Val2: 3}
			if got := matches(r, float64(i)); got != want {
				t.Errorf("%s(%d,1,3) = %v", tc.op, i, got)
			}
		}
	}
}

func TestDataMonitorTransitions(t *testing.T) {
	clock := core.NewFakeClock(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	ch := domain.Channel{ID: 7, Name: "North", DefaultBoard: 90}
	ch.Fields[7].Name = "温度"
	for _, tc := range []struct{ locale, title, calc string }{{"en", "Data monitor", "average"}, {"ja", "データ監視", "平均"}} {
		e := Engine{Clock: clock, Locale: tc.locale, Location: time.FixedZone("JST", 9*3600), PublicURL: "https://example.invalid/site/"}
		m := domain.Monitor{Kind: domain.MonitorData, Channel: ch.ID, NotifyID: 9, Rule: domain.DataRule{Field: "d8", Num: 2, Calc: "avg", Eval: "in", Val1: 1, Val2: 4}}
		m = e.Switch(m, true)
		for _, step := range []struct {
			rows           []domain.Point
			fired, latched bool
		}{
			{nil, false, false}, {[]domain.Point{point(0, 1, 3)}, true, true}, {[]domain.Point{point(1, 2, 3)}, false, true},
			{nil, false, true}, {[]domain.Point{point(2, 3, 4)}, false, false}, {[]domain.Point{point(3, 4, 2)}, true, true},
		} {
			var event *notify.Event
			m, event = e.OnIngest(m, ch, step.rows)
			if m.Notified != step.latched || (event != nil) != step.fired {
				t.Fatalf("m=%+v, event=%+v", m, event)
			}
			if event != nil {
				for _, part := range []string{"Tomoshibi", tc.title, "North (#7)", "温度 (d8)", tc.calc, "1 < x < 4", "+09:00", "https://example.invalid/site/boards/90"} {
					if !strings.Contains(event.Text(), part) {
						t.Errorf("missing %q in %q", part, event.Text())
					}
				}
				if !event.Time.Equal(clock.Now()) {
					t.Error("unexpected event time")
				}
			}
		}
	}
}

func TestAliveMonitorTransitions(t *testing.T) {
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, tc := range []struct{ locale, label string }{{"en", "Channel (#7)"}, {"ja", "チャネル (#7)"}} {
		clock := core.NewFakeClock(start)
		e := Engine{Clock: clock, Locale: tc.locale}
		ch := domain.Channel{ID: 7}
		m := domain.Monitor{Kind: domain.MonitorAlive, Channel: 7, AliveMinutes: 2, NotifyID: 9}
		if _, event := e.Tick(m, ch, 0); event != nil {
			t.Fatal("inactive monitor fired")
		}
		m = e.Switch(m, true)
		clock.Advance(2*time.Minute - time.Millisecond)
		if _, event := e.Tick(m, ch, 0); event != nil {
			t.Fatal("early alert")
		}
		clock.Advance(time.Millisecond)
		m, event := e.Tick(m, ch, 0)
		if !m.Notified || event == nil || !strings.Contains(event.Text(), tc.label) || !strings.Contains(event.Message, "2") {
			t.Fatalf("deadline: %+v, %+v", m, event)
		}
		clock.Advance(CheckInterval)
		if _, event = e.Tick(m, ch, 0); event != nil {
			t.Fatal("duplicate alert")
		}
		arrival := clock.Now().UnixMilli()
		m, event = e.OnIngest(m, ch, nil)
		if m.Notified || event != nil {
			t.Fatal("arrival did not re-arm")
		}
		clock.Advance(time.Minute)
		if _, event = e.Tick(m, ch, arrival); event != nil {
			t.Fatal("used switch time instead of arrival")
		}
		clock.Advance(time.Minute)
		m, event = e.Tick(m, ch, arrival)
		if !m.Notified || event == nil {
			t.Fatal("second silence did not fire")
		}
		m = e.Edit(m, domain.Monitor{AliveMinutes: 5, NotifyID: 8})
		if !m.Active || m.Notified || m.AliveMinutes != 5 || !m.ArmedAt.Equal(clock.Now()) || m.NotifyID != 8 {
			t.Fatalf("edit: %+v", m)
		}
		m = e.Switch(m, false)
		if m.Active || m.ArmedAt != nil || m.Notified {
			t.Fatalf("switch off: %+v", m)
		}
	}
}
