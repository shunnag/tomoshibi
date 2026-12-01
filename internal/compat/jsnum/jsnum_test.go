// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package jsnum

import (
	"bufio"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestFormat(t *testing.T) {
	tenth := 0.1 // Make the addition below use binary64 arithmetic.
	tests := []struct {
		in   float64
		want string
	}{
		{0, "0"},
		{math.Copysign(0, -1), "0"},
		{65, "65"},
		{65.2, "65.2"},
		{-12.5, "-12.5"},
		{tenth + 0.2, "0.30000000000000004"},
		{math.Nextafter(1e-6, 0), "9.999999999999997e-7"},
		{1e-6, "0.000001"},
		{math.Nextafter(1e-6, 1), "0.0000010000000000000002"},
		{1e-7, "1e-7"},
		{-1e-8, "-1e-8"},
		{1e-9, "1e-9"},
		{1e-10, "1e-10"},
		{1000000000000000128, "1000000000000000100"},
		{123456789012345680000, "123456789012345680000"},
		{math.Nextafter(1e21, 0), "999999999999999900000"},
		{1e21, "1e+21"},
		{math.Nextafter(1e21, math.Inf(1)), "1.0000000000000001e+21"},
		{1.5e300, "1.5e+300"},
		{math.SmallestNonzeroFloat64, "5e-324"},
		{-math.MaxFloat64, "-1.7976931348623157e+308"},
		{1013.25, "1013.25"},
	}
	for _, tt := range tests {
		if got := Format(tt.in); got != tt.want {
			t.Errorf("Format(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestGoldenTable(t *testing.T) {
	file, err := os.Open("testdata/golden.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	}()

	const prefix = "d1="
	buf := make([]byte, len(prefix), 64)
	copy(buf, prefix)
	seen := make(map[uint64]bool)
	scanner := bufio.NewScanner(file)
	for line := 1; scanner.Scan(); line++ {
		row := scanner.Text()
		if strings.HasPrefix(row, "#") {
			continue
		}
		hex, want, ok := strings.Cut(row, "\t")
		bits, err := strconv.ParseUint(hex, 16, 64)
		if !ok || len(hex) != 16 || err != nil || want == "" {
			t.Fatalf("golden.tsv:%d: malformed row %q", line, row)
		}
		if seen[bits] {
			t.Fatalf("golden.tsv:%d: duplicate input %s", line, hex)
		}
		seen[bits] = true
		f := math.Float64frombits(bits)
		if got := Format(f); got != want {
			t.Errorf("Format(bits %s) = %q, want %q", hex, got, want)
		}
		if got := string(AppendFloat(buf, f)); got != prefix+want {
			t.Errorf("AppendFloat(%q, bits %s) = %q, want %q", prefix, hex, got, prefix+want)
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if len(seen) < 10000 {
		t.Errorf("golden.tsv contains %d distinct values, want at least 10000", len(seen))
	}
}

func FuzzFormatRoundTrip(f *testing.F) {
	for _, value := range []float64{0, math.Copysign(0, -1), math.SmallestNonzeroFloat64,
		math.MaxFloat64, 1e-7, -1e-6, 1e21, 65.2} {
		f.Add(math.Float64bits(value))
	}
	f.Fuzz(func(t *testing.T, bits uint64) {
		value := math.Float64frombits(bits)
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return
		}
		s := Format(value)
		got, err := strconv.ParseFloat(s, 64)
		if err != nil {
			t.Fatalf("ParseFloat(%q) for bits %016x: %v", s, bits, err)
		}
		if value == 0 {
			bits = 0 // The required spelling "0" parses as positive zero.
		}
		if math.Float64bits(got) != bits {
			t.Fatalf("ParseFloat(%q) has bits %016x, want %016x", s, math.Float64bits(got), bits)
		}
	})
}
