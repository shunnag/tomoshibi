// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package compat

import "net/http"

// reasons are the bare English bodies of SPEC T8; 400 is the exception.
var reasons = map[int]string{
	http.StatusBadRequest:            "Invalid JSON format",
	http.StatusForbidden:             "Forbidden",
	http.StatusNotFound:              "Not Found",
	http.StatusRequestEntityTooLarge: "Payload Too Large",
	http.StatusTooManyRequests:       "Too Many Requests",
	http.StatusNotImplemented:        "Not Implemented",
	http.StatusInternalServerError:   "Internal Server Error",
	http.StatusInsufficientStorage:   "Insufficient Storage", // disk guard (storage.min_free_bytes)
}

// Text returns the plain-text error response of status (SPEC T8): the bare
// reason phrase, no JSON envelope, no trailing newline. It is the body sent
// with compat.trailing_newline off; Error adds the newline of the default.
func Text(status int) Response {
	body, ok := reasons[status]
	if !ok {
		body = http.StatusText(status)
	}
	return Response{Status: status, ContentType: ContentTypeText, Body: []byte(body)}
}

// Error returns the error response of status: Text followed by one LF when
// trailingNewline is set (SPEC T8 as amended by A1; the same switch,
// compat.trailing_newline, as the LF after JSON success bodies). Without
// the LF the official Arduino read() and getchannel() wait for their whole
// stream timeout on a non-200 reply. Content-Length counts the LF.
func Error(status int, trailingNewline bool) Response {
	r := Text(status)
	if trailingNewline {
		r.Body = append(r.Body, '\n')
	}
	return r
}

// OK is the 200 "OK" response of successful writes (SPEC 1.3, C-06); it
// never gets a trailing newline.
func OK() Response {
	return Response{Status: http.StatusOK, ContentType: ContentTypeText, Body: []byte("OK")}
}

// JSON wraps an encoded JSON body, appending one LF when trailingNewline is
// set (SPEC T6, T7).
func JSON(body []byte, trailingNewline bool) Response {
	if trailingNewline {
		body = append(body, '\n')
	}
	return Response{Status: http.StatusOK, ContentType: ContentTypeJSON, Body: body}
}

// Preflight is the answer to OPTIONS on any /api/v2 path (SPEC T10).
func Preflight() Response {
	return Response{Status: http.StatusNoContent, Header: []Header{
		{"Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS"},
		{"Access-Control-Allow-Headers", "Content-Type"},
		{"Access-Control-Max-Age", "86400"},
	}}
}

// NotImplemented marks handlers that are not implemented (a Handlers
// without a Device); the body has no trailing newline.
func NotImplemented() Response { return Text(http.StatusNotImplemented) }
