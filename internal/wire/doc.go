// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package wire owns the bytes of /api/v2 (DESIGN 8, ADR 0001): stock
// net/http behind a listener wrapper that repairs the request head, the
// dispatch of /api/v2 targets before any http.ServeMux, the net/http
// adapter that calls the pure handlers of internal/compat, lingering close,
// read and write deadlines and the connection cap.
//
// Pieces:
//
//   - RepairHead (head.go) is a pure function over the first request head of
//     a connection: Host injected or replaced, HTTP/1.0 /api/v2 requests
//     upgraded to HTTP/1.1 with Expect and Transfer-Encoding dropped, raw
//     spaces in the target percent-encoded on direct listeners (SPEC
//     T12a), empty lines before the request line dropped. FuzzRepairHead
//     checks it against net/http.
//   - Conn and Conns (conn.go) put the repair in front of net/http, answer a
//     head over MaxHeadBytes with a framed 431, close with a half-close and
//     a background drain (DefaultLinger), and cap open connections, per
//     source too, giving up idle and head-less ones first; Proxies
//     (proxies.go) names the trusted reverse proxies.
//   - NewServer, Dispatch and HTTPHandler (adapter.go) build the
//     http.Server (read deadlines, SPEC T17; a write deadline on every
//     response, SPEC A5), route /api/v2 first and write
//     every /api/v2 response with Content-Length, Connection: close and
//     Access-Control-Allow-Origin: * (never chunked, compressed or
//     redirected).
//
// Only the first request of a connection is repaired; later requests on a
// kept-alive UI connection go through net/http unchanged. An /api/v2
// response always closes its connection.
//
// Dependency direction: wire imports compat (types and handlers), limit
// and the standard library; it never imports api, webui or a store.
package wire
