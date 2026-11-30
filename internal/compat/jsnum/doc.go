// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package jsnum prints float64 values exactly as ECMAScript's
// Number.prototype.toString (and therefore JSON.stringify) does: shortest
// round-trip digits, integers without a fraction, -0 as "0", exponent form
// only below 1e-6 and from 1e21 ("1e-7", "1e+21") (SPEC R3).
//
// M0 state: signatures and a test skeleton; implemented in M1 (W3a) with a
// golden table of values generated once with a real ECMAScript engine
// (DESIGN 19.2). Pure, no I/O, standard library only.
package jsnum
