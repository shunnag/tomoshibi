// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package wire

import (
	"context"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/shunnag/tomoshibi/internal/compat"
	"github.com/shunnag/tomoshibi/internal/limit"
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

// DefaultIdleTimeout bounds the wait for the next request on a kept-alive
// connection (http.idle_timeout_s): only the web UI keeps connections, and
// an idle one holds a slot of the connection cap (it is the first to be
// given up when the cap is reached).
const DefaultIdleTimeout = 30 * time.Second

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
	// (non-/api/v2) connection (http.idle_timeout_s); 0 means
	// DefaultIdleTimeout.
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
		it = DefaultIdleTimeout
	}
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: rt,
		ReadTimeout:       rt,
		WriteTimeout:      wt,
		IdleTimeout:       it,
		MaxHeaderBytes:    MaxHeadBytes,
		BaseContext: func(net.Listener) context.Context {
			return context.WithValue(context.Background(), timeoutsKey{}, timeouts{read: rt, write: wt})
		},
		ConnContext: ConnContext,
		ConnState:   ConnState,
		ErrorLog:    cfg.ErrorLog,
	}
}

// timeouts are the server's read and write timeouts, carried in the base
// context of every request (NewServer).
type timeouts struct{ read, write time.Duration }

type timeoutsKey struct{}

func serverTimeouts(ctx context.Context) timeouts {
	t, _ := ctx.Value(timeoutsKey{}).(timeouts)
	return t
}

// armWriteDeadline sets the write deadline of the connection that carries
// r to now plus the server's WriteTimeout. HTTPHandler calls it when the
// reply is about to be written, so that the time a slow client took to send
// its body does not shorten the time for the reply. Without a server
// timeout in the context, or on a ResponseWriter without deadlines (tests),
// it does nothing.
func armWriteDeadline(w http.ResponseWriter, r *http.Request) {
	d := serverTimeouts(r.Context()).write
	if d <= 0 {
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(d))
}

// Dispatch sends every request whose path IsAPIPath to api and everything
// else to rest, so that no http.ServeMux ever sees an /api/v2 target (it
// would redirect while cleaning the path, SPEC T1).
//
// Guard: a request whose head the repair upgraded to HTTP/1.1 is always an
// /api/v2 request (RepairHead and net/http read the target the same way)
// and its reply closes the connection (ADR 0001). Should one ever reach
// rest, its reply gets Connection: close too, so that an HTTP/1.0 client
// is never left on a kept-alive connection it did not ask for.
func Dispatch(api, rest http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if IsAPIPath(r.URL.Path) {
			api.ServeHTTP(w, r)
			return
		}
		if h, ok := HeadFromContext(r.Context()); ok && h.Upgraded {
			w.Header().Set("Connection", "close")
		}
		rest.ServeHTTP(w, r)
	})
}

// HandlerConfig configures HTTPHandler. Every function is called once per
// request, so that runtime settings take effect without a restart.
type HandlerConfig struct {
	// MaxBody returns the largest accepted body (ingest.max_body_bytes).
	MaxBody func() int64
	// ParseBudget returns the bytes of request bodies that may be read and
	// processed at the same time across the process
	// (ingest.parse_budget_bytes); nil or a value <= 0: no budget.
	ParseBudget func() int64
	// Now returns the arrival time of a request; nil means time.Now.
	Now func() time.Time
	// Log receives the (rate-limited) warnings; nil means slog.Default().
	Log *slog.Logger
	// Proxies are the trusted reverse proxies: for their requests the
	// client address (compat.Request.Client) comes from X-Forwarded-For.
	Proxies *Proxies
}

// HTTPHandler adapts a compat Server to net/http: it reads the body of the
// routes that take one (POST and PUT, compat.TakesBody; at most MaxBody
// bytes), calls the handler and writes the response with explicit
// Content-Length, Access-Control-Allow-Origin: * and Connection: close,
// never chunked or compressed (SPEC T4, T5, T9). No other request has its
// body read: GET, DELETE, OPTIONS and unknown routes answer without
// buffering anything.
//
// A body declared larger than MaxBody is not read at all: the request is
// marked BodyTooLarge (413, SPEC I7), no "100 Continue" is sent, and the
// connection is closed after the reply; the lingering close of Conn drains
// what the client still sends. A chunked body is read up to MaxBody+1
// bytes. When the body cannot be read completely (read deadline, reset,
// broken chunking) the handler is not called and the connection is closed
// without an answer: nothing is answered before the body is complete
// (SPEC T17).
//
// Bodies are processed inside a process-wide byte budget (ParseBudget):
// once a body has arrived in full, the request reserves its length and
// returns it when the handler has answered, so that the bodies parsed and
// processed at a time stay within the budget. A request that finds the
// budget spent waits, at most until the read timeout of the server has
// passed since it reached the handler; then it is closed without an
// answer, as a body that never arrived would be. The budget is not held
// while a body is still arriving: a client that declares a large body and
// stalls cannot keep others waiting (it holds a connection slot and the
// bytes it sent, until its read deadline).
//
// Requests arrive here after the head repair of Conn: net/http sees an
// HTTP/1.0 /api/v2 request as HTTP/1.1, and Request.Proto reports the
// version the client sent.
//
// The handler context of the routes that change data is not cancelled when
// the client half-closes its side after sending the request (simple socket
// senders do): net/http reads that EOF as a dead connection and cancels the
// request context, but the request is complete and its answer can still be
// delivered. Reads keep the request context, bounded by the server's write
// timeout, so that a client that goes away stops its query; a read whose
// context ends is closed without an answer (compat.Response.Abort).
//
// The write deadline is re-armed (WriteTimeout of NewServer) after the body
// has been read and the handler has answered, right before the reply is
// written (SPEC A5).
func HTTPHandler(s Server, c HandlerConfig) http.Handler {
	if c.Now == nil {
		c.Now = time.Now
	}
	budget := &limit.Budget{}
	warn := &limit.Sampler{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received := c.Now()
		req := &compat.Request{
			Method:      r.Method,
			Path:        r.URL.EscapedPath(),
			RawQuery:    r.URL.RawQuery,
			Proto:       r.Proto,
			ContentType: r.Header.Get("Content-Type"),
			RemoteAddr:  r.RemoteAddr,
			Client:      c.Proxies.ClientAddr(r),
			Received:    received,
		}
		if h, ok := HeadFromContext(r.Context()); ok && h.Upgraded {
			req.Proto = h.Proto
		}
		to := serverTimeouts(r.Context())
		start := time.Now() // real time: the budget wait is bounded by the socket's read deadline
		route, _ := compat.Match(req.Method, req.Path)
		release := func() {}
		if compat.TakesBody(route) {
			max := c.MaxBody()
			if r.ContentLength > max {
				req.BodyTooLarge = true
			} else {
				body, err := readBody(r, max)
				if err != nil {
					panic(http.ErrAbortHandler) // net/http closes without a response
				}
				if int64(len(body)) > max {
					req.BodyTooLarge = true
				} else {
					req.Body = body
					var capacity int64
					if c.ParseBudget != nil {
						capacity = c.ParseBudget()
					}
					ctx := r.Context()
					if to.read > 0 {
						var cancel context.CancelFunc
						ctx, cancel = context.WithDeadline(ctx, start.Add(to.read))
						defer cancel()
					}
					if release, err = budget.Acquire(ctx, int64(len(body)), capacity); err != nil {
						if ok, n := warn.Allow("budget", time.Now()); ok {
							logger(c.Log).Warn("request dropped: the parse budget (ingest.parse_budget_bytes) stayed spent for the whole read timeout",
								"budget_bytes", capacity, "remote", r.RemoteAddr, "suppressed", n)
						}
						panic(http.ErrAbortHandler) // as a body that never arrived
					}
				}
			}
		}
		ctx := r.Context()
		switch {
		case compat.Detached(route):
			ctx = context.WithoutCancel(ctx)
		case to.write > 0:
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, to.write)
			defer cancel()
		}
		resp := func() compat.Response {
			defer release()
			return s.Serve(ctx, req)
		}()
		if resp.Abort {
			panic(http.ErrAbortHandler)
		}
		armWriteDeadline(w, r)
		WriteHTTP(w, resp)
	})
}

// bodyChunk is the first buffer of a body read; it grows as bytes arrive.
const bodyChunk = 64 << 10

// readBody reads the request body: exactly Content-Length bytes, or a
// chunked body up to max+1 bytes. The buffer grows with what has arrived
// (never beyond the declared length), so a client that declares a large
// body and then stalls holds no more memory than it sent.
func readBody(r *http.Request, max int64) ([]byte, error) {
	limit := max + 1
	if r.ContentLength >= 0 {
		limit = r.ContentLength
	}
	b := make([]byte, 0, min(limit, bodyChunk))
	for int64(len(b)) < limit {
		if len(b) == cap(b) {
			b = append(b, 0)[:len(b)]
			b = b[:len(b):min(int64(cap(b)), limit)]
		}
		n, err := r.Body.Read(b[len(b):cap(b)])
		b = b[:len(b)+n]
		if err == io.EOF {
			if r.ContentLength >= 0 && int64(len(b)) < limit {
				return nil, io.ErrUnexpectedEOF
			}
			return b, nil
		}
		if err != nil {
			return nil, err
		}
	}
	return b, nil
}

func logger(l *slog.Logger) *slog.Logger {
	if l == nil {
		return slog.Default()
	}
	return l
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
