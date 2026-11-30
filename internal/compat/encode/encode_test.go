// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package encode

import (
	"testing"

	"github.com/shunnag/tomoshibi/internal/domain"
)

func TestAppendString(t *testing.T) {
	t.Skip("M1 W3d: not implemented yet")
	tests := map[string]string{
		"door open":    `"door open"`,
		"a\"b\\c":      `"a\"b\\c"`,
		"<&>":          `"<&>"`,
		"line\nbreak":  `"line\nbreak"`,
		"\x01":         `"\u0001"`,
		"\xe6\xb8\xa9": "\"\xe6\xb8\xa9\"",
		"\xe2\x80\xa8": "\"\xe2\x80\xa8\"",
	}
	for in, want := range tests {
		if got := string(AppendString(nil, in)); got != want {
			t.Errorf("AppendString(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestAppendPoint(t *testing.T) {
	t.Skip("M1 W3d: not implemented yet")
	var p domain.Point
	p.SetValue(0, 23.5)
	p.SetValue(2, 3)
	p.HasLoc, p.Lat, p.Lng = true, 35.6, 139.7
	p.Cmnt = "door open"
	p.Hide = domain.HideTrue
	p.Created = 1764471605120
	want := `{"d1":23.5,"d3":3,"loc":[139.7,35.6],"cmnt":"door open","hide":true,"created":"2025-11-30T03:00:05.120Z"}`
	if got := string(AppendPoint(nil, p)); got != want {
		t.Errorf("AppendPoint = %s, want %s", got, want)
	}
}

func TestAppendLevel1(t *testing.T) {
	t.Skip("M1 W3d: not implemented yet")
	if got := string(AppendLevel1(nil, "a1b2c3d4e5f60718", 70001)); got != `{"writeKey":"a1b2c3d4e5f60718","ch":"70001"}` {
		t.Errorf("AppendLevel1 = %s", got)
	}
}

func TestAppendChannelShapes(t *testing.T) {
	t.Skip("M1 W3d: owner and public shapes against the member order of SPEC 2.2 (vectors c13-*)")
}
