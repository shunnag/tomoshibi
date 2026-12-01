// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package compat

import (
	"time"
)

// Request is one /api/v2 request as delivered by the wire layer.
type Request struct {
	Method string
	// Path is the path of the request target (absolute-form already reduced
	// to its path), not percent-decoded.
	Path string
	// RawQuery is the query of the request target exactly as received
	// (without "?"), not decoded.
	RawQuery string
	Proto    string // "HTTP/1.0" or "HTTP/1.1"
	// ContentType is the Content-Type header value ("" when absent). It is
	// not consulted for /data and /dataarray (SPEC I1).
	ContentType string
	// Body is the complete request body (exactly Content-Length bytes, or
	// the decoded chunked body). Empty for a request without a body.
	Body []byte
	// BodyTooLarge is set by the wire layer when the body exceeded
	// ingest.max_body_bytes; Body is then empty and the answer is 413.
	BodyTooLarge bool
	RemoteAddr   string
	// Client is the address of the client for per-source limits and logs:
	// the peer's IP address, or for a trusted reverse proxy the client it
	// names in X-Forwarded-For (wire.Proxies.ClientAddr). "" means
	// RemoteAddr.
	Client string
	// Received is the arrival time of the request (one per request, C1).
	Received time.Time
}

// source returns the client address of r (Client, else RemoteAddr).
func (r *Request) source() string {
	if r.Client != "" {
		return r.Client
	}
	return r.RemoteAddr
}

// Header is one extra response header, emitted in order.
type Header struct {
	Name, Value string
}

// Response is the result of a handler. The wire layer adds
// Content-Length, Access-Control-Allow-Origin: *, Connection: close and
// Date, and never anything else (SPEC T4, T5, T9, T15).
type Response struct {
	Status      int
	ContentType string // "" for 204
	Body        []byte
	Header      []Header // extra headers (OPTIONS preflight)
	// Abort asks the wire layer to close the connection without an answer:
	// a read whose client went away or whose time ran out.
	Abort bool
}

// Content types of /api/v2 responses (SPEC T6, T8).
const (
	ContentTypeText = "text/plain; charset=utf-8"
	ContentTypeJSON = "application/json; charset=utf-8"
)

// Config is the part of the runtime settings the handlers need.
type Config struct {
	TrailingNewline bool  // compat.trailing_newline (T7; error bodies: T8 as amended by A1)
	DailyCapStatus  int   // compat.daily_cap_status: 429 or 413
	MaxBodyBytes    int64 // ingest.max_body_bytes (enforced by the wire layer)
	MaxPoints       int   // ingest.max_points_per_request; 0 = no limit
}
