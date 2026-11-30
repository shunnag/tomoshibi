// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package monitor

import (
	"encoding/json"
	"fmt"
	"math"
	"testing"

	"github.com/shunnag/tomoshibi/internal/domain"
)

func TestParseAlive(t *testing.T) {
	for _, tc := range []struct {
		input            string
		minutes          int
		active, notified bool
		id               int64
	}{
		{`{"alive":1,"notify":"","active":"false","notified":true}`, 1, false, true, 0},
		{`{"alive":"10080","notify":"9223372036854775807","active":"true"}`, 10080, true, false, math.MaxInt64},
		{`{"minutes":1.5e1,"notify":123,"active":true,"notified":"false"}`, 15, true, false, 123},
		{`{"alive":1,"notify":null}`, 1, false, false, 0},
	} {
		m, err := Parse(domain.MonitorAlive, []byte(tc.input))
		if err != nil || m.AliveMinutes != tc.minutes || m.Active != tc.active || m.Notified != tc.notified || m.NotifyID != tc.id {
			t.Errorf("Parse(%s) = %+v, %v", tc.input, m, err)
		}
	}
	for _, input := range []string{`{}`, `{"alive":0}`, `{"alive":"10081"}`, `{"alive":1.5}`, `{"alive":true}`, `{"alive":null}`,
		`{"alive":"1.00000000000000000001"}`, `{"alive":1,"minutes":2}`, `{"alive":1,"notify":"1e2"}`,
		`{"alive":1,"notify":-1}`, `{"alive":1,"notify":9223372036854775808}`, `{"alive":1,"notify":true}`,
		`{"alive":1,"active":"yes"}`, `{"alive":1,"notified":0}`, `{"alive":1}{}`} {
		if _, err := Parse(domain.MonitorAlive, []byte(input)); err == nil {
			t.Errorf("accepted %s", input)
		}
	}
}

func TestParseDataRule(t *testing.T) {
	for _, tc := range []struct {
		key   string
		value any
		valid bool
	}{
		{"field", "d1", true}, {"field", "d9", false}, {"field", "D1", false}, {"field", 1, false},
		{"num", "1", true}, {"num", "10", true}, {"num", 0, false}, {"num", 11, false}, {"num", "2.2", false},
		{"calc", "average", true}, {"calc", "total", false}, {"eval", "in", true}, {"eval", "out", true}, {"eval", "near", false},
		{"val1", "-.25e1", true}, {"val1", "NaN", false}, {"val1", "1e400", false}, {"val1", nil, false}, {"val1", "", false},
		{"val2", "", true}, {"val2", "garbage", false}, {"index", "2", true}, {"index", -1, false}, {"index", 1.5, false},
	} {
		t.Run(fmt.Sprintf("%s=%v", tc.key, tc.value), func(t *testing.T) {
			in := map[string]any{"field": "d8", "num": 2, "calc": "avg", "eval": "gt", "val1": 1, "val2": 3}
			in[tc.key] = tc.value
			raw, err := json.Marshal(in)
			if err != nil {
				t.Fatal(err)
			}
			m, err := Parse(domain.MonitorData, raw)
			if (err == nil) != tc.valid {
				t.Fatalf("Parse(%s): %v", raw, err)
			}
			if err == nil && (m.Rule.Calc != "avg" || (m.Rule.Eval == "gt" && m.Rule.Val2 != 0)) {
				t.Errorf("rule %+v", m.Rule)
			}
			if tc.key == "index" && tc.valid && m.Pos != 2 {
				t.Errorf("index %d", m.Pos)
			}
		})
	}
	for _, input := range []string{
		`{"field":"d2","num":1,"calc":"min","eval":"in","val1":0}`,
		`{"field":"d2","num":1,"calc":"min","eval":"out","val1":0,"val2":""}`,
		`{"field":"d2","num":1,"calc":"min","eval":"in","val1":1,"val2":1}`,
		`{"field":"d2","num":1,"calc":"min","eval":"out","val1":1,"val2":-1}`,
		`{"field":"d2","num":1,"calc":"max","eval":"gt"}`,
	} {
		if _, err := Parse(domain.MonitorData, []byte(input)); err == nil {
			t.Errorf("accepted %s", input)
		}
	}
}
