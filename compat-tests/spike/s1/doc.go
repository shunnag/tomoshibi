// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package s1 is wire spike S1 (docs/adr/0001-wire-layer.md): it measures how a
// stock net/http server behaves on the transport-level compatibility cases of
// SPEC 1.1, with and without a prototype listener wrapper that repairs the
// request head before net/http parses it.
//
// Nothing here is product code. The prototype handler answers every /api/v2
// request with fixed bodies (it has no store and accepts any key); it exists
// only to observe framing. The real request reader and adapter are milestone
// M1 work in internal/wire.
//
// Run "go test ./compat-tests/spike/s1 -run TestS1 -v" to print the results
// table; add "-s1.long" for the 10-second body pause of Appendix C item 15
// and "-s1.out FILE" to write the table to a file.
package s1
