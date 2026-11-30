// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package qsform parses query strings and form bodies the way the device
// API needs (SPEC T12, 1.5, 1.8, C-36):
//
//   - query values are kept raw (undecoded) and percent-decoded; "+" is
//     read as a space only by DecodeTime (start, end, date), never in keys;
//   - raw ":" and other unencoded bytes are legal; an invalid "%" escape is
//     kept literally;
//   - form bodies with bracket nesting (data[0][d1]=..., brackets raw or
//     percent-encoded, empty index "data[][d1]" appends, indices sorted
//     numerically with gaps allowed, top-level d1.. members form one point).
//
// M0 state: signatures and a test skeleton; implemented in M1 (W3b). Pure,
// no I/O, standard library only.
package qsform
