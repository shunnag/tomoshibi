// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package palette

import (
	"math"
	"slices"
	"testing"
)

// TestFilesMatchRules fails when a JSON file was edited by hand or a rule
// changed without "go generate ./internal/palette".
func TestFilesMatchRules(t *testing.T) {
	field, state, heat := Generate()
	if !slices.Equal(field, Field()) || !slices.Equal(state, State()) || !slices.Equal(heat, Heat()) {
		t.Fatal("palette files differ from generate.go: run go generate ./internal/palette")
	}
}

func okl(t *testing.T, hex string) (L, C, H float64) {
	t.Helper()
	l, a, b, err := ParseHex(hex)
	if err != nil {
		t.Fatalf("%s: %v", hex, err)
	}
	h := math.Atan2(b, a) * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	return l, math.Hypot(a, b), h
}

func hueDist(a, b float64) float64 {
	d := math.Abs(a - b)
	return math.Min(d, 360-d)
}

// TestFieldSemantics checks the index meanings of SPEC Appendix A.1:
// colour n belongs to the hue family users chose it for.
func TestFieldSemantics(t *testing.T) {
	f := Field()
	if len(slices.Compact(slices.Sorted(slices.Values(f)))) != 12 {
		t.Fatal("field colours are not distinct")
	}
	families := []struct {
		name   string
		lo, hi float64 // OKLCH hue range in degrees
	}{
		{"blue", 220, 270}, {"red", 20, 50}, {"orange", 50, 80}, {"purple", 290, 330}, {"green", 140, 175},
		{"sky blue", 210, 250}, {"pink", 330, 360}, {"brown", 45, 75}, {"yellow-green", 115, 140},
		{"cyan", 190, 215}, {"yellow", 95, 115},
	}
	for i, fam := range families {
		_, c, h := okl(t, f[i])
		if c < 0.05 || h < fam.lo || h > fam.hi {
			t.Errorf("colour %d (%s) = %s: hue %.0f chroma %.2f, want a %s", i+1, f[i], f[i], h, c, fam.name)
		}
	}
	if l, c, _ := okl(t, f[11]); l > 0.1 || c > 0.02 {
		t.Errorf("colour 12 = %s, want black", f[11])
	}
}

// TestStateSemantics checks SPEC Appendix A.2: row 1 a grey ramp from
// black to white, row 2 the eight named hues in order, rows 3-4 pale and
// rows 5-8 progressively darker versions of the same column.
func TestStateSemantics(t *testing.T) {
	s := State()
	prevL := -1.0
	for i := 0; i < 8; i++ {
		l, c, _ := okl(t, s[i])
		if c > 0.005 || l <= prevL {
			t.Errorf("state %d = %s is not the next grey of a rising ramp", i+1, s[i])
		}
		prevL = l
	}
	if s[0] != "#000000" || s[7] != "#FFFFFF" {
		t.Errorf("grey ramp ends %s..%s, want black..white", s[0], s[7])
	}
	hues := []struct {
		name   string
		center float64
	}{{"red", 29}, {"orange", 58}, {"yellow", 105}, {"green", 142}, {"cyan", 195}, {"blue", 264}, {"purple", 305}, {"pink", 350}}
	for col, want := range hues {
		_, c, h := okl(t, s[8+col])
		if c < 0.1 || hueDist(h, want.center) > 15 {
			t.Errorf("state %d = %s: hue %.0f, want vivid %s", 9+col, s[8+col], h, want.name)
		}
		baseL, _, _ := okl(t, s[8+col])
		prev := 2.0
		for row := 2; row < 8; row++ {
			idx := row*8 + col
			l, c, h2 := okl(t, s[idx])
			if l >= prev {
				t.Errorf("state %d = %s is not darker than the row above", idx+1, s[idx])
			}
			prev = l
			if c > 0.02 && hueDist(h2, h) > 20 {
				t.Errorf("state %d = %s left the %s family (hue %.0f)", idx+1, s[idx], want.name, h2)
			}
			if row <= 3 && l <= baseL {
				t.Errorf("state %d = %s is not paler than its base hue", idx+1, s[idx])
			}
			if row >= 5 && l >= baseL {
				t.Errorf("state %d = %s is not darker than its base hue", idx+1, s[idx])
			}
		}
	}
}

// TestHeatSemantics checks SPEC Appendix A.3: ten steps, cold to hot.
func TestHeatSemantics(t *testing.T) {
	h := Heat()
	prev := 400.0
	for i, c := range h {
		_, _, hue := okl(t, c)
		if hue >= prev {
			t.Errorf("heat step %d = %s: hue %.0f does not move from blue towards red", i, c, hue)
		}
		prev = hue
	}
}
