// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package wire

import (
	"context"
	"io"
	"net"
	"strconv"
	"sync"
	"time"
)

// DefaultLinger bounds the drain of unread input after the server closes a
// connection (DESIGN 8.3 lingering close).
const DefaultLinger = 2 * time.Second

// Options configure the connections of one listener.
type Options struct {
	// Direct marks a listener that clients reach without a reverse proxy:
	// raw spaces in the first request target are percent-encoded
	// (SPEC T12a, "on the built-in listener only").
	Direct bool
	// Linger bounds the drain after close: 0 means DefaultLinger, a
	// negative value closes at once.
	Linger time.Duration
}

func (o Options) linger() time.Duration {
	if o.Linger == 0 {
		return DefaultLinger
	}
	return o.Linger
}

// Conn is a server connection of the wire layer. It repairs the head of
// the first request before net/http reads it (RepairHead), answers a head
// over MaxHeadBytes itself, and closes with a lingering close: the write
// side is shut down at once (the client sees the end of the response),
// unread input is drained for up to Options.Linger in the background, and
// only then is the socket closed, so trailing bytes from sloppy clients do
// not turn into a TCP reset that destroys the reply.
//
// Conn never sets read deadlines itself: the head is read inside the first
// Read call net/http makes, under the deadline net/http has set.
type Conn struct {
	net.Conn
	opt   Options
	owner *Conns
	slot  bool // holds a slot of the connection cap

	// Read state; net/http never calls Read concurrently.
	headRead bool
	pending  []byte
	pendErr  error
	head     HeadInfo

	closeOnce sync.Once
}

type closeWriter interface {
	CloseWrite() error
}

// Head returns what the repair found in the head of the first request. It
// is valid once net/http has read that head, i.e. inside handlers.
func (c *Conn) Head() HeadInfo { return c.head }

// Read returns the repaired head of the first request, then the
// connection's bytes unchanged.
func (c *Conn) Read(p []byte) (int, error) {
	if !c.headRead {
		c.headRead = true
		c.readHead()
	}
	if len(c.pending) > 0 {
		n := copy(p, c.pending)
		c.pending = c.pending[n:]
		if len(c.pending) == 0 {
			c.pending = nil
		}
		return n, nil
	}
	if c.pendErr != nil {
		return 0, c.pendErr
	}
	return c.Conn.Read(p)
}

// readHead reads until the end of the first request head and stores the
// repaired head and any bytes read beyond it in c.pending.
func (c *Conn) readHead() {
	buf := make([]byte, 0, 1024)
	chunk := make([]byte, 4096)
	scanned := 0
	for {
		n, err := c.Conn.Read(chunk)
		buf = append(buf, chunk[:n]...)
		skip := leadingBlank(buf)
		if end := headEnd(buf[skip:], scanned-skip-2); end >= 0 {
			if skip+end > MaxHeadBytes {
				c.headTooLarge()
				return
			}
			out, info := RepairHead(buf, RepairOptions{RawSpaces: c.opt.Direct})
			if len(out)-(len(buf)-skip-end) > MaxHeadBytes {
				c.headTooLarge()
				return
			}
			c.head, c.pending, c.pendErr = info, out, err
			return
		}
		scanned = len(buf)
		if len(buf) > MaxHeadBytes {
			c.headTooLarge()
			return
		}
		if err != nil {
			// Incomplete head (read deadline, EOF, reset): nothing can be
			// answered. Only the error is handed over, so that net/http
			// closes silently instead of answering an unframed 400 to the
			// partial line.
			c.pendErr = err
			return
		}
	}
}

// headTooLarge answers 431 with the /api/v2 framing (SPEC T4, T5, T9; the
// target is unknown) and makes net/http see the end of the connection.
func (c *Conn) headTooLarge() {
	const body = "Request Header Fields Too Large"
	resp := "HTTP/1.1 431 Request Header Fields Too Large\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Length: " + strconv.Itoa(len(body)) + "\r\n" +
		"Access-Control-Allow-Origin: *\r\n" +
		"Connection: close\r\n\r\n" + body
	// The reply fits in any socket buffer; the deadline only guarantees
	// that this write can never hold the connection (SPEC A5).
	_ = c.SetWriteDeadline(time.Now().Add(MinWriteTimeout)) // Conn does not override deadlines
	_, _ = io.WriteString(c.Conn, resp)
	c.pending, c.pendErr = nil, io.EOF
}

// CloseWrite shuts down the writing side (net/http calls it before closing
// a connection whose request body it did not finish reading).
func (c *Conn) CloseWrite() error {
	if cw, ok := c.Conn.(closeWriter); ok {
		return cw.CloseWrite()
	}
	return nil
}

// Close starts the lingering close and returns at once; it is idempotent.
// net/http calls Close synchronously while shutting down, so the drain
// runs in its own goroutine. The connection-cap slot is released, and
// Conns.Wait returns, only when the socket is really closed.
func (c *Conn) Close() error {
	c.closeOnce.Do(func() {
		cw, ok := c.Conn.(closeWriter)
		d := c.opt.linger()
		if !ok || d < 0 {
			_ = c.Conn.Close()
			c.owner.release(c.slot)
			return
		}
		_ = cw.CloseWrite()
		go c.drain(d)
	})
	return nil
}

func (c *Conn) drain(d time.Duration) {
	defer c.owner.release(c.slot)
	// net/http may still move the read deadline after it called Close: when
	// a write fails (a slow reader past its write deadline, SPEC A5) it
	// closes the connection from inside the handler and then clears the
	// deadline while it aborts its background read. A timer therefore
	// bounds the drain as well.
	stop := time.AfterFunc(d, func() { _ = c.Conn.Close() })
	defer stop.Stop()
	_ = c.SetReadDeadline(time.Now().Add(d)) // Conn does not override deadlines
	buf := make([]byte, 2048)
	for {
		if _, err := c.Conn.Read(buf); err != nil {
			break
		}
	}
	_ = c.Conn.Close()
}

// Conns counts the open connections of a server: it enforces the
// connection cap (http.max_connections) on its listeners and lets shutdown
// wait for lingering closes.
type Conns struct {
	sem chan struct{} // nil: no cap

	mu   sync.Mutex
	open int
	idle chan struct{} // closed while open == 0
}

// NewConns returns a connection set with at most max connections accepted
// through its listeners at a time (max <= 0: no cap).
func NewConns(max int) *Conns {
	s := &Conns{idle: make(chan struct{})}
	close(s.idle)
	if max > 0 {
		s.sem = make(chan struct{}, max)
	}
	return s
}

// Open returns the number of connections not yet fully closed.
func (s *Conns) Open() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.open
}

// Wait blocks until every connection is fully closed (lingering closes
// included) or ctx ends.
func (s *Conns) Wait(ctx context.Context) error {
	s.mu.Lock()
	idle := s.idle
	s.mu.Unlock()
	select {
	case <-idle:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Conn wraps one already-accepted connection (the in-process vector path).
// It does not count against the cap.
func (s *Conns) Conn(c net.Conn, opt Options) *Conn { return s.wrap(c, opt, false) }

func (s *Conns) wrap(c net.Conn, opt Options, slot bool) *Conn {
	s.mu.Lock()
	if s.open == 0 {
		s.idle = make(chan struct{})
	}
	s.open++
	s.mu.Unlock()
	return &Conn{Conn: c, opt: opt, owner: s, slot: slot}
}

func (s *Conns) release(slot bool) {
	if slot && s.sem != nil {
		<-s.sem
	}
	s.mu.Lock()
	s.open--
	if s.open == 0 {
		close(s.idle)
	}
	s.mu.Unlock()
}

// Listener wraps l: accepted connections are *Conn, and Accept waits while
// the cap is reached (the client waits in the listen backlog meanwhile).
func (s *Conns) Listener(l net.Listener, opt Options) net.Listener {
	return &listener{Listener: l, conns: s, opt: opt, done: make(chan struct{})}
}

type listener struct {
	net.Listener
	conns *Conns
	opt   Options
	done  chan struct{}
	once  sync.Once
}

func (l *listener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	if sem := l.conns.sem; sem != nil {
		select {
		case sem <- struct{}{}:
		case <-l.done:
			_ = c.Close()
			return nil, net.ErrClosed
		}
	}
	return l.conns.wrap(c, l.opt, true), nil
}

func (l *listener) Close() error {
	l.once.Do(func() { close(l.done) })
	return l.Listener.Close()
}

type ctxKey struct{}

// ConnContext is the http.Server ConnContext hook: it makes the *Conn
// reachable from request contexts (HeadFromContext).
func ConnContext(ctx context.Context, c net.Conn) context.Context {
	if wc, ok := c.(*Conn); ok {
		return context.WithValue(ctx, ctxKey{}, wc)
	}
	return ctx
}

// HeadFromContext returns what the repair found in the first request head
// of the connection that carries the request. Only the first request of a
// connection is repaired; an /api/v2 request always closes its connection,
// so for /api/v2 handlers the result describes their own request.
func HeadFromContext(ctx context.Context) (HeadInfo, bool) {
	c, ok := ctx.Value(ctxKey{}).(*Conn)
	if !ok {
		return HeadInfo{}, false
	}
	return c.Head(), true
}
