// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package palette

import (
	"fmt"
	"math"
)

// The rules below generate every table. Colours are designed in OKLab /
// OKLCH (a perceptual colour space), converted to sRGB and, when out of the
// sRGB gamut, brought inside by lowering the chroma (hue and lightness
// kept).

// FieldRule documents field.json.
const FieldRule = "Index n keeps the hue family that SPEC Appendix A.1 assigns to colour n " +
	"(1 blue, 2 red, 3 orange, 4 purple, 5 green, 6 sky blue, 7 pink, 8 brown, 9 yellow-green, 10 cyan, 11 yellow, 12 black). " +
	"Where the colour-blind-safe Okabe-Ito set has a member of that family it is used " +
	"(1 blue, 2 vermillion, 3 orange, 5 bluish green, 6 sky blue, 7 reddish purple, 11 yellow, 12 black); " +
	"the other four are generated in OKLCH (4 purple L0.50 C0.20 h305, 8 brown L0.48 C0.09 h60, " +
	"9 yellow-green L0.78 C0.17 h128, 10 cyan L0.80 C0.12 h205)."

// StateRule documents state.json.
const StateRule = "8 x 8 grid, states 1-64. Row 1: greys with OKLab lightness i/7 (black to white). " +
	"Row 2: base hues red h29 L0.62, orange h58 L0.74, yellow h105 L0.92, green h142 L0.70, cyan h195 L0.85, " +
	"blue h264 L0.50, purple h305 L0.55, pink h350 L0.72, chroma 0.25 before gamut mapping. " +
	"Rows 3-8: the base hue of the same column mixed in OKLab with white (row 3: 72 %, row 4: 50 %, row 5: 25 %) " +
	"or with black (row 6: 20 %, row 7: 40 %, row 8: 60 %)."

// HeatRule documents heat.json.
const HeatRule = "Ten OKLCH steps from cold to hot: hue from 265 to 30 degrees in equal steps, " +
	"lightness 0.40 0.50 0.62 0.74 0.82 0.86 0.88 0.80 0.70 0.62, chroma 0.17 before gamut mapping."

// Generate returns the three tables.
func Generate() (field, state, heat []string) {
	okabeIto := map[int]string{1: "#0072B2", 2: "#D55E00", 3: "#E69F00", 5: "#009E73", 6: "#56B4E9", 7: "#CC79A7", 11: "#F0E442", 12: "#000000"}
	generated := map[int]lch{4: {0.50, 0.20, 305}, 8: {0.48, 0.09, 60}, 9: {0.78, 0.17, 128}, 10: {0.80, 0.12, 205}}
	for i := 1; i <= 12; i++ {
		if c, ok := okabeIto[i]; ok {
			field = append(field, c)
		} else {
			field = append(field, generated[i].hex())
		}
	}

	for i := 0; i < 8; i++ {
		state = append(state, lab{L: float64(i) / 7}.hex())
	}
	bases := []lch{{0.62, 0.25, 29}, {0.74, 0.25, 58}, {0.92, 0.25, 105}, {0.70, 0.25, 142},
		{0.85, 0.25, 195}, {0.50, 0.25, 264}, {0.55, 0.25, 305}, {0.72, 0.25, 350}}
	baseLab := make([]lab, len(bases))
	for i, b := range bases {
		baseLab[i] = b.inGamut().lab()
		state = append(state, baseLab[i].hex())
	}
	white, black := lab{L: 1}, lab{L: 0}
	mixes := []struct {
		to lab
		t  float64
	}{{white, 0.72}, {white, 0.50}, {white, 0.25}, {black, 0.20}, {black, 0.40}, {black, 0.60}}
	for _, m := range mixes {
		for _, b := range baseLab {
			state = append(state, b.mix(m.to, m.t).hex())
		}
	}

	ls := []float64{0.40, 0.50, 0.62, 0.74, 0.82, 0.86, 0.88, 0.80, 0.70, 0.62}
	for i, l := range ls {
		h := 265 - float64(i)*(265-30)/9
		heat = append(heat, lch{l, 0.17, h}.hex())
	}
	return field, state, heat
}

type lab struct{ L, A, B float64 }

type lch struct{ L, C, H float64 }

func (c lch) lab() lab {
	r := c.H * math.Pi / 180
	return lab{c.L, c.C * math.Cos(r), c.C * math.Sin(r)}
}

// inGamut lowers the chroma until the colour fits sRGB.
func (c lch) inGamut() lch {
	if c.lab().inGamut() {
		return c
	}
	lo, hi := 0.0, c.C
	for i := 0; i < 40; i++ {
		mid := (lo + hi) / 2
		if (lch{c.L, mid, c.H}).lab().inGamut() {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lch{c.L, lo, c.H}
}

func (c lch) hex() string { return c.inGamut().lab().hex() }

func (x lab) mix(y lab, t float64) lab {
	return lab{x.L + (y.L-x.L)*t, x.A + (y.A-x.A)*t, x.B + (y.B-x.B)*t}
}

// linear converts OKLab to linear sRGB (Ottosson's matrices).
func (x lab) linear() (r, g, b float64) {
	l := x.L + 0.3963377774*x.A + 0.2158037573*x.B
	m := x.L - 0.1055613458*x.A - 0.0638541728*x.B
	s := x.L - 0.0894841775*x.A - 1.2914855480*x.B
	l, m, s = l*l*l, m*m*m, s*s*s
	return 4.0767416621*l - 3.3077115913*m + 0.2309699292*s,
		-1.2684380046*l + 2.6097574011*m - 0.3413193965*s,
		-0.0041960863*l - 0.7034186147*m + 1.7076147010*s
}

func (x lab) inGamut() bool {
	r, g, b := x.linear()
	const eps = 1e-7
	return r >= -eps && r <= 1+eps && g >= -eps && g <= 1+eps && b >= -eps && b <= 1+eps
}

func (x lab) hex() string {
	r, g, b := x.linear()
	return fmt.Sprintf("#%02X%02X%02X", channel(r), channel(g), channel(b))
}

func channel(v float64) int {
	v = math.Max(0, math.Min(1, v))
	if v <= 0.0031308 {
		v *= 12.92
	} else {
		v = 1.055*math.Pow(v, 1/2.4) - 0.055
	}
	return int(math.Round(v * 255))
}

// ParseHex converts "#RRGGBB" to OKLab (used by tests and tools).
func ParseHex(s string) (L, A, B float64, err error) {
	var r, g, b int
	if _, err = fmt.Sscanf(s, "#%02X%02X%02X", &r, &g, &b); err != nil {
		return 0, 0, 0, err
	}
	lin := func(c int) float64 {
		v := float64(c) / 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	lr, lg, lb := lin(r), lin(g), lin(b)
	l := math.Cbrt(0.4122214708*lr + 0.5363015264*lg + 0.0514459929*lb)
	m := math.Cbrt(0.2119034982*lr + 0.6806995451*lg + 0.1073969566*lb)
	sv := math.Cbrt(0.0883024619*lr + 0.2817188376*lg + 0.6299787005*lb)
	return 0.2104542553*l + 0.7936177850*m - 0.0040720468*sv,
		1.9779984951*l - 2.4285922050*m + 0.4505937099*sv,
		0.0259040371*l + 0.7827717662*m - 0.8086757660*sv, nil
}
