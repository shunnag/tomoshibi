// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import (
	"strings"
	"testing"

	"github.com/shunnag/tomoshibi/internal/store"
)

var foldSeeds = []string{"", "AA:BB:cc", "aa:bb:CC", "K", "k", "\u212a", "\u017f", "S", "s", "\xff", "\xfe", "\xff\xfe", "\u00df", "SS", "\u1e9e", "\u03a3", "\u03c2", "\u03c3", "a+b%20", "\u0130", "i", "\u0131", "I"}

// FuzzFoldCase: foldCase(a) == foldCase(b) exactly when strings.EqualFold
// accepts the pair, so the constant-time comparison keeps the matching
// rule of SPEC 1.8.
func FuzzFoldCase(f *testing.F) {
	for _, a := range foldSeeds {
		for _, b := range foldSeeds {
			f.Add(a, b)
		}
	}
	f.Fuzz(func(t *testing.T, a, b string) {
		if got, want := foldCase(a) == foldCase(b), strings.EqualFold(a, b); got != want {
			t.Fatalf("%q %q: fold equal %v, EqualFold %v", a, b, got, want)
		}
	})
}

func TestMatchDeviceKey(t *testing.T) {
	keys := []store.DeviceKey{{Key: "aa:bb", Channel: 1}, {Key: "AA:BB", Channel: 2}, {Key: "Cc", Channel: 3}}
	for _, tc := range []struct {
		forms []string
		want  int64
	}{
		{[]string{"AA:BB"}, 2},       // exact wins over a folded match listed first
		{[]string{"Aa:bB"}, 1},       // folded: first key in list order
		{[]string{"x", "aa:bb"}, 1},  // the decoded form
		{[]string{"cc", "AA:BB"}, 2}, // exact on any form before folding
		{[]string{"CC"}, 3},
		{[]string{"zz"}, 0},
		{nil, 0},
	} {
		if got := matchDeviceKey(tc.forms, keys); got != tc.want {
			t.Errorf("%q: %d, want %d", tc.forms, got, tc.want)
		}
	}
}
