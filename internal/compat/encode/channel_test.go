// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package encode

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
)

func freshChannel() domain.ChannelView {
	created := time.Date(2025, 11, 30, 12, 0, 5, 120999999, time.FixedZone("JST", 9*60*60))
	return domain.ChannelView{Channel: domain.Channel{
		ID: 70001, UserID: 82, ReadKey: "f0e1d2c3b4a59687", WriteKey: "a1b2c3d4e5f60718",
		Created: created, Modified: created.Add(time.Second), DefaultBoard: 901,
	}}
}

func TestAppendChannelShapes(t *testing.T) {
	fresh := freshChannel()
	configured := fresh
	ch := &configured.Channel
	ch.Name, ch.Desc = "温度", "door\n\"A\""
	ch.Fields[0] = domain.Field{Name: "<℃>", Color: "12"}
	ch.Public, ch.ShowLocation, ch.Lng, ch.Lat = true, true, 139.7, -1e-7
	ch.PhotoID, ch.PhotoTitle = "https://example.invalid/x?a=1&b=2", "夜"
	ch.DefaultBoard = 0 // The owner deleted the default board.
	ch.Thresh = map[string]float64{"d8": 1e21, "d2": 0, "d1": 1e-6}
	ch.Prop, ch.DevKeys = []string{"co2map", "<&>"}, []string{"AA:BB", "a+%\n"}
	ch.CreatedZone = domain.ZoneLocal
	configured.Charts, configured.DataPerDay = 12, 3
	configured.State = domain.ChannelState{
		DayCount: 495, LastPost: 1000,
		LastPoint: &domain.Point{
			Channel: ch.ID, Seq: 42, Created: -1, Has: 0x82, D: [8]float64{1: 2.5, 7: 8},
			HasLoc: true, Lng: 9, Lat: 5, Cmnt: "backfill", Hide: domain.HideTrue,
		},
	}
	configured.Alive = &domain.Monitor{AliveMinutes: 60, NotifyID: 103, Active: true}
	configured.DataRules = []domain.Monitor{
		{Rule: domain.DataRule{Field: "d1", Num: 5, Calc: "avg", Eval: "gt", Val1: 1e-7}, Notified: true},
		{Rule: domain.DataRule{Field: "d8", Num: 1, Calc: "min", Eval: "in", Val1: -3, Val2: 1e21}, NotifyID: 104, Active: true},
	}

	const (
		id         = `{"ch":"70001"`
		keys       = `,"readKey":"f0e1d2c3b4a59687","writeKey":"a1b2c3d4e5f60718"`
		dates      = `,"user":"82","created":"2025-11-30T03:00:05.120Z","modified":"2025-11-30T03:00:06.120Z"`
		fields2to8 = `,"d2":{"name":"","color":"2"},"d3":{"name":"","color":"3"},"d4":{"name":"","color":"4"}` +
			`,"d5":{"name":"","color":"5"},"d6":{"name":"","color":"6"},"d7":{"name":"","color":"7"},"d8":{"name":"","color":"8"}`
		freshSettings = dates + `,"lastpost":"1970-01-01T00:00:00.000Z","charts":0,"dataperday":0` +
			`,"chName":"","chDesc":"","d1":{"name":"","color":"1"}` + fields2to8 +
			`,"public":false,"showlocation":false,"loc":[0,0],"photoid":"","phototitle":"","bd":"901","d_ch":true`
		settings = dates + `,"lastpost":"1970-01-01T00:00:01.000Z","charts":12,"dataperday":3` +
			`,"chName":"温度","chDesc":"door\n\"A\"","d1":{"name":"<℃>","color":"12"}` + fields2to8 +
			`,"public":true,"showlocation":true,"loc":[139.7,-1e-7]` +
			`,"photoid":"https://example.invalid/x?a=1&b=2","phototitle":"夜","d_ch":true`
		ownerSettings = `,"thresh":{"d1":0.000001,"d2":0,"d8":1e+21},"prop":["co2map","<&>"]`
		monitors      = `,"devkeys":["AA:BB","a+%\n"],"alive":{"alive":60,"notify":"103","active":true,"notified":false}` +
			`,"dmons":[{"field":"d1","num":5,"calc":"avg","eval":"gt","val1":1e-7,"val2":0,"notify":"","active":false,"notified":true},` +
			`{"field":"d8","num":1,"calc":"min","eval":"in","val1":-3,"val2":1e+21,"notify":"104","active":true,"notified":false}],"createdZone":"local"`
	)
	lastData := fmt.Sprintf(`,"lastdata":{"d2":2.5,"d8":8,"loc":[9,5],"cmnt":"backfill","created":"1969-12-31T23:59:59.999Z","_id":"%08x%016x"}`, 70001, 42)
	for _, tc := range []struct {
		name  string
		view  domain.ChannelView
		owner bool
		want  string
	}{
		{"fresh public", fresh, false, id + freshSettings + "}"},
		{"fresh owner", fresh, true, id + keys + freshSettings + `,"thresh":{},"prop":[],"devkeys":[],"createdZone":"auto"}`},
		{"configured public", configured, false, id + settings + lastData + "}"},
		{"configured owner", configured, true, id + keys + settings + ownerSettings + monitors + lastData + "}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkAppend(t, AppendChannel([]byte(prefix), tc.view, tc.owner), tc.want)
		})
	}
}

func TestAppendChannels(t *testing.T) {
	first := freshChannel()
	second := first
	second.Channel.ID = 70002
	for _, tc := range []struct {
		name     string
		channels []domain.ChannelView
		want     string
	}{
		{"nil", nil, "[]"},
		{"empty", []domain.ChannelView{}, "[]"},
		{"two owners", []domain.ChannelView{first, second},
			"[" + string(AppendChannel(nil, first, true)) + "," + string(AppendChannel(nil, second, true)) + "]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkAppend(t, AppendChannels([]byte(prefix), tc.channels), tc.want)
		})
	}
}

// Appendix C.4: getchannel reads through the next quote-comma (or end of
// line), copies the key into a 20-byte C buffer, and parses leading id digits.
func TestArduinoGetChannel(t *testing.T) {
	v := freshChannel()
	for _, tc := range []struct {
		name string
		wire []byte
	}{
		{"level 1", AppendLevel1(nil, v.Channel.WriteKey, v.Channel.ID)},
		{"full", AppendChannel(nil, v, true)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			extract := func(member string) string {
				_, tail, found := strings.Cut(string(tc.wire), `"`+member+`":"`)
				if !found {
					t.Fatalf("missing %s", member)
				}
				value, _, _ := strings.Cut(tail, `",`)
				return value
			}
			var key [20]byte
			n := copy(key[:len(key)-1], extract("writeKey"))
			var ch int64
			_, err := fmt.Sscanf(extract("ch"), "%d", &ch)
			if string(key[:n]) != v.Channel.WriteKey || err != nil || ch != v.Channel.ID {
				t.Errorf("Arduino parser read key %q, channel %d, err %v", key[:n], ch, err)
			}
		})
	}
}
