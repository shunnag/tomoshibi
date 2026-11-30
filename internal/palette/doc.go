// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package palette holds Tomoshibi's colour tables as replaceable data files
// (DESIGN 12.6, SPEC Appendix A): field.json (12 field colours, the values
// of a channel's dN.color "1".."12"), state.json (64 state-chart colours for
// data values 1..64) and heat.json (10 map heat steps, cold to hot).
//
// The tables are our own, produced by generate.go from the rules documented
// there; no colour table of the original service is used. SPEC Appendix A
// fixes only the meaning of the indices (which index is which hue family,
// which state rows are greys, base hues, pale and dark rows); those
// meanings are asserted by palette_test.go. Run "go generate
// ./internal/palette" after changing a rule; the test fails when the files
// and the rules disagree. An operator may override each file from the data
// directory (milestone M2, A7).
//
// Dependency direction: standard library only.
package palette
