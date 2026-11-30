// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package qsform

import (
	"reflect"
	"testing"
)

func TestParseQuery(t *testing.T) {
	t.Skip("M1 W3b: not implemented yet")
	tests := []struct {
		raw  string
		key  string
		want Pair
	}{
		{"devKey=AA:BB:CC:DD:EE:01&level=1", "devKey", Pair{"devKey", "AA:BB:CC:DD:EE:01", "AA:BB:CC:DD:EE:01"}},
		{"devKey=ab+c%d", "devKey", Pair{"devKey", "ab+c%d", "ab+c%d"}},
		{"devKey=AA%3ABB", "devKey", Pair{"devKey", "AA%3ABB", "AA:BB"}},
		{"readKey=&n=1", "readKey", Pair{"readKey", "", ""}},
		{"_=1764471600000&n=1", "n", Pair{"n", "1", "1"}},
	}
	for _, tt := range tests {
		got, ok := ParseQuery(tt.raw).Get(tt.key)
		if !ok || got != tt.want {
			t.Errorf("ParseQuery(%q).Get(%q) = %+v, %v; want %+v", tt.raw, tt.key, got, ok, tt.want)
		}
	}
}

func TestDecodeTime(t *testing.T) {
	t.Skip("M1 W3b: not implemented yet")
	for raw, want := range map[string]string{
		"2026-11-30%2012:00:00":       "2026-11-30 12:00:00",
		"2026-11-30+12:00:00":         "2026-11-30 12:00:00",
		"2026-11-30T00:00:00+09:00":   "2026-11-30T00:00:00 09:00",
		"2026-11-30T00:00:00%2B09:00": "2026-11-30T00:00:00+09:00",
	} {
		if got := DecodeTime(raw); got != want {
			t.Errorf("DecodeTime(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestParseForm(t *testing.T) {
	t.Skip("M1 W3b: not implemented yet")
	tests := []struct {
		body string
		want Form
	}{
		{"writeKey=k&data%5B0%5D%5Bd1%5D=1.5&data%5B1%5D%5Bd1%5D=2.5",
			Form{Top: map[string]string{"writeKey": "k"}, Elements: []map[string]string{{"d1": "1.5"}, {"d1": "2.5"}}, HasData: true}},
		{"data[1][d1]=2&data[0][d1]=1&writeKey=k",
			Form{Top: map[string]string{"writeKey": "k"}, Elements: []map[string]string{{"d1": "1"}, {"d1": "2"}}, HasData: true}},
		{"data[5][d1]=5&data[][d1]=6&writeKey=k",
			Form{Top: map[string]string{"writeKey": "k"}, Elements: []map[string]string{{"d1": "5"}, {"d1": "6"}}, HasData: true}},
		{"writeKey=k&d1=1&d2=2",
			Form{Top: map[string]string{"writeKey": "k", "d1": "1", "d2": "2"}}},
	}
	for _, tt := range tests {
		got, err := ParseForm([]byte(tt.body))
		if err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("ParseForm(%q) = %+v, %v; want %+v", tt.body, got, err, tt.want)
		}
	}
}
