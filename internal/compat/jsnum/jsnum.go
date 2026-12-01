// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package jsnum

import (
	"math"
	"strconv"
)

// AppendFloat appends the ECMAScript string form of f to dst. f must be
// finite: NaN and infinities never reach the encoder (SPEC I9).
func AppendFloat(dst []byte, f float64) []byte {
	if f == 0 {
		return append(dst, '0') // Both signs of zero have the same spelling.
	}
	if abs := math.Abs(f); abs >= 1e-6 && abs < 1e21 {
		return strconv.AppendFloat(dst, f, 'f', -1, 64)
	}

	dst = strconv.AppendFloat(dst, f, 'e', -1, 64)
	// strconv pads single-digit exponents. Only e-07, e-08 and e-09
	// can occur here because positive exponents start at 21.
	n := len(dst)
	if dst[n-4] == 'e' && dst[n-2] == '0' {
		dst[n-2] = dst[n-1]
		dst = dst[:n-1]
	}
	return dst
}

// Format returns the ECMAScript string form of f.
func Format(f float64) string {
	return string(AppendFloat(nil, f))
}
