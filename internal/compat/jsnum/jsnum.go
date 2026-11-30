// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package jsnum

// AppendFloat appends the ECMAScript string form of f to dst. f must be
// finite: NaN and infinities never reach the encoder (SPEC I9).
func AppendFloat(dst []byte, f float64) []byte {
	panic("jsnum: not implemented (M1 W3a)")
}

// Format returns the ECMAScript string form of f.
func Format(f float64) string {
	return string(AppendFloat(nil, f))
}
