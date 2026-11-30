// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package wire

import (
	"context"
	"io"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/shunnag/tomoshibi/internal/compat"
)

// Server is the entry point of the /api/v2 handlers.
type Server interface {
	Serve(ctx context.Context, r *compat.Request) compat.Response
}

// Read timeouts of the device-facing listeners (SPEC T17,
// http.read_timeout_s).
const (
	DefaultReadTimeout = 60 * time.Second
	MinReadTimeout     = 30 * time.Second
)

// ServerConfig holds the transport settings of NewServer.
type ServerConfig struct {
	// ReadTimeout bounds reading a request head and its body together;
	// 0 means DefaultReadTimeout. Callers enforce MinReadTimeout on
	// configured values (tests use shorter ones).
	ReadTimeout time.Duration
	// IdleTimeout bounds the wait for the next request on a kept-alive
	// (non-/api/v2) connection; 0 means two minutes.
	IdleTimeout time.Duration
	ErrorLog    *log.Logger
}

// NewServer returns the http.Server of every listener: plain HTTP/1.x,
// head and body read deadlines from ReadTimeout (slow senders that stay
// within it are served, SPEC T17), heads up to MaxHeadBytes on kept-alive
// connections (the first head of a connection is limited by Conn), the
// ConnContext hook that HeadFromContext needs, and keep-alive for
// everything that is not /api/v2. Serve it on listeners from
// Conns.Listener.
func NewServer(h http.Handler, cfg ServerConfig) *http.Server {
	rt := cfg.ReadTimeout
	if rt <= 0 {
		rt = DefaultReadTimeout
	}
	it := cfg.IdleTimeout
	if it <= 0 {
		it = 2 * time.Minute
	}
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: rt,
		ReadTimeout:       rt,
		IdleTimeout:       it,
		MaxHeaderBytes:    MaxHeadBytes,
		ConnContext:       ConnContext,
		ErrorLog:          cfg.ErrorLog,
	}
}

// Dispatch sends every request whose path IsAPIPath to api and everything
// else to rest, so that no http.ServeMux ever sees an /api/v2 target (it
// would redirect while cleaning the path, SPEC T1).
func Dispatch(api, rest http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if IsAPIPath(r.URL.Path) {
			api.ServeHTTP(w, r)
			return
		}
		rest.ServeHTTP(w, r)
	})
}

// HTTPHandler adapts a compat Server to net/http: it reads the whole body
// (at most maxBody bytes), calls the handler and writes the response with
// explicit Content-Length, Access-Control-Allow-Origin: * and
// Connection: close, never chunked or compressed (SPEC T4, T5, T9).
//
// A body declared larger than maxBody is not read at all: the request is
// marked BodyTooLarge (413, SPEC I7), no "100 Continue" is sent, and the
// connection is closed after the reply; the lingering close of Conn drains
// what the client still sends. A chunked body is read up to maxBody+1
// bytes. When the body cannot be read completely (read deadline, reset,
// broken chunking) the handler is not called and the connection is closed
// without an answer: nothing is answered before the body is complete
// (SPEC T17).
//
// Requests arrive here after the head repair of Conn: net/http sees an
// HTTP/1.0 /api/v2 request as HTTP/1.1, and Request.Proto reports the
// version the client sent.
//
// The handler context is not cancelled when the client half-closes its
// side after sending the request (simple socket senders do): net/http
// reads that EOF as a dead connection and cancels the request context,
// but the request is complete and its answer can still be delivered.
func HTTPHandler(s Server, maxBody func() int64, now func() time.Time) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received := now()
		limit := maxBody()
		req := &compat.Request{
			Method:      r.Method,
			Path:        r.URL.EscapedPath(),
			RawQuery:    r.URL.RawQuery,
			Proto:       r.Proto,
			ContentType: r.Header.Get("Content-Type"),
			RemoteAddr:  r.RemoteAddr,
			Received:    received,
		}
		if h, ok := HeadFromContext(r.Context()); ok && h.Upgraded {
			req.Proto = h.Proto
		}
		if r.ContentLength > limit {
			req.BodyTooLarge = true
		} else {
			body, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
			switch {
			case err != nil:
				panic(http.ErrAbortHandler) // net/http closes without a response
			case int64(len(body)) > limit:
				req.BodyTooLarge = true
			default:
				req.Body = body
			}
		}
		resp := s.Serve(context.WithoutCancel(r.Context()), req)
		WriteHTTP(w, resp)
	})
}

// WriteHTTP writes resp through net/http with the fixed /api/v2 headers.
// net/http removes Content-Length from a 204 (RFC 9110 section 8.6; SPEC
// T10 as amended).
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
