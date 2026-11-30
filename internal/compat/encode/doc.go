// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package encode writes the JSON bodies of /api/v2 with a fixed member
// order (never encoding/json map order): data rows (SPEC R1-R9), channel
// objects in the owner and public shapes (SPEC 2.2, 1.8), the getchannel
// level=1 reply (C-03) and strings escaped exactly as ECMAScript
// JSON.stringify escapes them (no HTML escaping). Output is compact and on a
// single line; the trailing LF of T7 is added by the caller.
//
// M0 state: signatures and a test skeleton; implemented in M1 (W3d). Pure,
// no I/O; imports domain and compat/jsnum.
package encode
