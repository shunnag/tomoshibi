// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package wire

import (
	"context"
	"io"
	"log"
	"net"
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

// Write timeouts of every response (SPEC A5, http.write_timeout_s): a
// client that reads its reply too slowly loses the connection instead of
// holding a connection slot indefinitely.
const (
	DefaultWriteTimeout = 60 * time.Second
	MinWriteTimeout     = 10 * time.Second
)

// ServerConfig holds the transport settings of NewServer.
type ServerConfig struct {
	// ReadTimeout bounds reading a request head and its body together;
	// 0 means DefaultReadTimeout. Callers enforce MinReadTimeout on
	// configured values (tests use shorter ones).
	ReadTimeout time.Duration
	// WriteTimeout bounds writing a response, counted from the moment the
	// response starts: for /api/v2 when the request body has been read
	// (a slow sender within ReadTimeout keeps its full write time), for
	// everything else when the request head has been read. 0 means
	// DefaultWriteTimeout; callers enforce MinWriteTimeout on configured
	// values (tests use shorter ones).
	WriteTimeout time.Duration
	// IdleTimeout bounds the wait for the next request on a kept-alive
	// (non-/api/v2) connection; 0 means two minutes.
	IdleTimeout time.Duration
	ErrorLog    *log.Logger
}

// NewServer returns the http.Server of every listener: plain HTTP/1.x,
// head and body read deadlines from ReadTimeout (slow senders that stay
// within it are served, SPEC T17), a write deadline on every response from
// WriteTimeout (SPEC A5; net/http arms it when a request head has been
// read, HTTPHandler re-arms it when an /api/v2 reply starts), heads up to
// MaxHeadBytes on kept-alive connections (the first head of a connection
// is limited by Conn), the ConnContext hook that HeadFromContext needs, and
// keep-alive for everything that is not /api/v2. Serve it on listeners
// from Conns.Listener.
func NewServer(h http.Handler, cfg ServerConfig) *http.Server {
	rt := cfg.ReadTimeout
	if rt <= 0 {
		rt = DefaultReadTimeout
	}
	wt := cfg.WriteTimeout
	if wt <= 0 {
		wt = DefaultWriteTimeout
	}
	it := cfg.IdleTimeout
	if it <= 0 {
		it = 2 * time.Minute
	}
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: rt,
		ReadTimeout:       rt,
		WriteTimeout:      wt,
		IdleTimeout:       it,
		MaxHeaderBytes:    MaxHeadBytes,
		BaseContext: func(net.Listener) context.Context {
			return context.WithValue(context.Background(), writeTimeoutKey{}, wt)
		},
		ConnContext: ConnContext,
		ErrorLog:    cfg.ErrorLog,
	}
}

type writeTimeoutKey struct{}

// armWriteDeadline sets the write deadline of the connection that carries
// r to now plus the server's WriteTimeout. HTTPHandler calls it when the
// reply is about to be written, so that the time a slow client took to send
// its body does not shorten the time for the reply. Without a server
// timeout in the context, or on a ResponseWriter without deadlines (tests),
// it does nothing.
func armWriteDeadline(w http.ResponseWriter, r *http.Request) {
	d, ok := r.Context().Value(writeTimeoutKey{}).(time.Duration)
	if !ok || d <= 0 {
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(d))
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
//
// The write deadline is re-armed (WriteTimeout of NewServer) after the body
// has been read and the handler has answered, right before the reply is
// written (SPEC A5).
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
		armWriteDeadline(w, r)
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
