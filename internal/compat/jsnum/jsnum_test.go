// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package jsnum

import (
	"math"
	"testing"
)

func TestFormat(t *testing.T) {
	t.Skip("M1 W3a: not implemented yet")
	tests := []struct {
		in   float64
		want string
	}{
		{0, "0"},
		{math.Copysign(0, -1), "0"},
		{65, "65"},
		{65.2, "65.2"},
		{-12.5, "-12.5"},
		{0.1 + 0.2, "0.30000000000000004"},
		{1e-6, "0.000001"},
		{1e-7, "1e-7"},
		{123456789012345680000, "123456789012345680000"},
		{1e21, "1e+21"},
		{1.5e300, "1.5e+300"},
		{5e-324, "5e-324"},
		{1013.25, "1013.25"},
	}
	for _, tt := range tests {
		if got := Format(tt.in); got != tt.want {
			t.Errorf("Format(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestGoldenTable(t *testing.T) {
	t.Skip("M1 W3a: golden table (testdata/golden.tsv, 10,000 values from an ECMAScript engine) not generated yet")
}
