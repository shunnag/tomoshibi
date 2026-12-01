// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package encode

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/shunnag/tomoshibi/internal/domain"
)

const prefix = "prefix:"

func checkAppend(t *testing.T, got []byte, want string) {
	t.Helper()
	if string(got) != prefix+want {
		t.Errorf("appended bytes\n got %q\nwant %q", got, prefix+want)
	}
}

func TestAppendString(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"empty", "", `""`},
		{"plain", "door open", `"door open"`},
		{"punctuation", "a\"b\\c/<&>", `"a\"b\\c/<&>"`},
		{"short escapes", "\b\f\n\r\t", `"\b\f\n\r\t"`},
		{"hex escapes", "\x00\x01\x07\x0b\x0e\x1a\x1f", `"\u0000\u0001\u0007\u000b\u000e\u001a\u001f"`},
		{"raw Unicode", "温🌡\u2028\u2029\x7f\u0085", "\"温🌡\u2028\u2029\x7f\u0085\""},
		{"literal backslash u", `\ud800`, `"\\ud800"`},
		{"unpaired units", "\xed\xa0\x80x\xed\xaf\xbf/\xed\xb0\x80\xed\xbf\xbf", `"\ud800x\udbff/\udc00\udfff"`},
		{"paired units", "\xed\xa0\xbd\xed\xb8\x80", `"😀"`},
		{"high then pair then low", "\xed\xa0\x80\xed\xaf\xbf\xed\xbf\xbf\xed\xb0\x80", "\"\\ud800\U0010ffff\\udc00\""},
		{"malformed bytes", "\xff\xed\xa0", `"���"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkAppend(t, AppendString([]byte(prefix), tc.in), tc.want)
		})
	}
}

func FuzzAppendString(f *testing.F) {
	for _, s := range []string{"", "温\n\\\"\x00", "<&>\u2028", "😀", "\xed\xa0\x80", "\xed\xa0\xbd\xed\xb8\x80", "\xff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		wire := AppendString(nil, s)
		if !utf8.Valid(wire) || bytes.ContainsAny(wire, "\r\n") {
			t.Fatalf("expected one line of UTF-8, got %q", wire)
		}
		var decoded string
		if err := json.Unmarshal(wire, &decoded); err != nil {
			t.Fatalf("invalid JSON string %q: %v", wire, err)
		}
		if utf8.ValidString(s) && decoded != s {
			t.Fatalf("decoded %q, want %q", decoded, s)
		}
	})
}

func TestAppendTime(t *testing.T) {
	for _, tc := range []struct {
		ms   int64
		want string
	}{
		{-62135596800000, `"0001-01-01T00:00:00.000Z"`},
		{-1, `"1969-12-31T23:59:59.999Z"`},
		{0, `"1970-01-01T00:00:00.000Z"`},
		{951782400007, `"2000-02-29T00:00:00.007Z"`},
		{1764471605120, `"2025-11-30T03:00:05.120Z"`},
		{253402300799999, `"9999-12-31T23:59:59.999Z"`},
	} {
		t.Run(tc.want, func(t *testing.T) {
			checkAppend(t, AppendTime([]byte(prefix), tc.ms), tc.want)
		})
	}
}

func TestAppendPoint(t *testing.T) {
	full := domain.Point{
		Has: 0xff, D: [8]float64{23.5, 0, 1e-6, 1e-7, 1e20, 1e21, -42, math.Copysign(0, -1)},
		HasLoc: true, Lat: -35.6, Lng: 1e-7, Cmnt: "door\n<&>", Hide: domain.HideTrue,
		Created: 1764471605120, Received: 123, Seq: 8, Channel: 99, Batch: 5,
	}
	sparse := domain.Point{Hide: domain.HideFalse, Lat: 5, Lng: 10}
	sparse.SetValue(7, 0)
	sparse.SetValue(2, 12)
	sparse.D[0] = 99 // Only the presence mask determines which fields appear.
	for _, tc := range []struct {
		name  string
		point domain.Point
		want  string
	}{
		{"bare", domain.Point{}, `{"created":"1970-01-01T00:00:00.000Z"}`},
		{"location at zero", domain.Point{HasLoc: true}, `{"loc":[0,0],"created":"1970-01-01T00:00:00.000Z"}`},
		{"sparse", sparse, `{"d3":12,"d8":0,"hide":false,"created":"1970-01-01T00:00:00.000Z"}`},
		{"all members", full, `{"d1":23.5,"d2":0,"d3":0.000001,"d4":1e-7,"d5":100000000000000000000,"d6":1e+21,"d7":-42,"d8":0,"loc":[1e-7,-35.6],"cmnt":"door\n<&>","hide":true,"created":"2025-11-30T03:00:05.120Z"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkAppend(t, AppendPoint([]byte(prefix), tc.point), tc.want)
		})
	}
}

func TestAppendPoints(t *testing.T) {
	newer := domain.Point{Created: 1, Has: 1, D: [8]float64{2}, Hide: domain.HideTrue}
	older := domain.Point{Has: 1, D: [8]float64{1}}
	for _, tc := range []struct {
		name   string
		points []domain.Point
		want   string
	}{
		{"nil", nil, "[]"},
		{"empty", []domain.Point{}, "[]"},
		{"newest first including hidden", []domain.Point{newer, older}, `[{"d1":2,"hide":true,"created":"1970-01-01T00:00:00.001Z"},{"d1":1,"created":"1970-01-01T00:00:00.000Z"}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkAppend(t, AppendPoints([]byte(prefix), tc.points), tc.want)
		})
	}
}

// Appendix C.3: a line reader can consume the entire batch and the first
// three fields can be scanned directly from the opening bracket.
func TestArduinoRead(t *testing.T) {
	p := domain.Point{Has: 7, D: [8]float64{23.4, 51, 1013.25}, Cmnt: "door\nopen"}
	const row = `{"d1":23.4,"d2":51,"d3":1013.25,"cmnt":"door\nopen","created":"1970-01-01T00:00:00.000Z"}`
	for _, n := range []int{1, 3000} {
		ps := make([]domain.Point, n)
		for i := range ps {
			ps[i] = p
		}
		wire := string(AppendPoints(nil, ps))
		if wire != "["+strings.Repeat(row+",", n-1)+row+"]" {
			t.Fatalf("unexpected wire bytes for %d rows", n)
		}
		var a, b, c float64
		if _, err := fmt.Sscanf(wire, `[{"d1":%f,"d2":%f,"d3":%f,`, &a, &b, &c); err != nil || a != 23.4 || b != 51 || c != 1013.25 {
			t.Fatalf("fixed-pattern read for %d rows: %g, %g, %g, %v", n, a, b, c, err)
		}
	}
}

func TestAppendLevel1(t *testing.T) {
	for _, tc := range []struct {
		key  string
		id   int64
		want string
	}{
		{"a1b2c3d4e5f60718", 70001, `{"writeKey":"a1b2c3d4e5f60718","ch":"70001"}`},
		{"a\"b\\c<&>", 1000000, `{"writeKey":"a\"b\\c<&>","ch":"1000000"}`},
	} {
		checkAppend(t, AppendLevel1([]byte(prefix), tc.key, tc.id), tc.want)
	}
}
