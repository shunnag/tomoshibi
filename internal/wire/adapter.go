// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package wire

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/shunnag/tomoshibi/internal/compat"
)

// Server is the entry point of the /api/v2 handlers.
type Server interface {
	Serve(ctx context.Context, r *compat.Request) compat.Response
}

// HTTPHandler adapts a compat Server to net/http: it reads the whole body
// (at most maxBody bytes), calls the handler and writes the response with
// explicit Content-Length, Access-Control-Allow-Origin: * and
// Connection: close, never chunked or compressed (SPEC T4, T5, T9).
//
// Known limits of this path (ADR 0001): net/http answers an HTTP/1.0
// request with an HTTP/1.0 status line and rejects a missing Host or a raw
// space before the handler runs; it drops Content-Length on 204. The M1
// request-head repair listener addresses the first group.
func HTTPHandler(s Server, maxBody func() int64, now func() time.Time) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received := now()
		limit := maxBody()
		body, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
		req := &compat.Request{
			Method:      r.Method,
			Path:        r.URL.EscapedPath(),
			RawQuery:    r.URL.RawQuery,
			Proto:       r.Proto,
			ContentType: r.Header.Get("Content-Type"),
			RemoteAddr:  r.RemoteAddr,
			Received:    received,
		}
		switch {
		case err != nil:
			// A broken body read (timeout, reset) gets no answer worth
			// sending; treat it like an empty body.
		case int64(len(body)) > limit:
			req.BodyTooLarge = true
		default:
			req.Body = body
		}
		resp := s.Serve(r.Context(), req)
		WriteHTTP(w, resp)
	})
}

// WriteHTTP writes resp through net/http with the fixed /api/v2 headers.
func WriteHTTP(w http.ResponseWriter, resp compat.Response) {
	h := w.Header()
	if resp.ContentType != "" {
		h.Set("Content-Type", resp.ContentType)
	}
	h.Set("Content-Length", strconv.Itoa(len(resp.Body)))
	h.Set("Access-Control-Allow-Origin", "*")
	for _, x := range resp.Header {
		h.Set(x.Name, x.Value)
	}
	h.Set("Connection", "close")
	w.WriteHeader(resp.Status)
	_, _ = w.Write(resp.Body)
}
