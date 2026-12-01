// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package wire

import (
	"container/list"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shunnag/tomoshibi/internal/limit"
)

// DefaultLinger bounds the drain of unread input after the server closes a
// connection (DESIGN 8.3 lingering close).
const DefaultLinger = 2 * time.Second

// DefaultWriteStall is how long a write must have made no progress before
// a full connection cap may give its connection up (see Conns); writeChunk
// is the size of the pieces in which a capped connection writes, so that
// a slow but live reader shows progress.
const (
	DefaultWriteStall = 5 * time.Second
	writeChunk        = 8 << 10
)

// Options configure the connections of one listener.
type Options struct {
	// Direct marks a listener that clients reach without a reverse proxy:
	// raw spaces in the first request target are percent-encoded
	// (SPEC T12a, "on the built-in listener only"). Connections from a
	// trusted proxy (ConnLimits.Proxies) are never direct.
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
	slot  bool       // holds a slot of the connection cap
	peer  netip.Addr // remote IP address (invalid for pipes)
	src   bool       // counted against the per-source limit
	elem  *list.Element
	state atomic.Int32 // http.ConnState reported by net/http (ConnState)
	// writing is the time (Unix ns) at which the write in progress started
	// or last made progress; 0 while no write is in progress. Only
	// connections holding a slot track it.
	writing atomic.Int64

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

// Write writes p. A connection that holds a slot of the cap writes in
// pieces of writeChunk bytes and records when the write last made
// progress, so that the cap can tell a stalled writer (a client that
// stopped reading) from a slow one; other connections write p as is.
func (c *Conn) Write(p []byte) (int, error) {
	if !c.slot {
		return c.Conn.Write(p)
	}
	defer c.writing.Store(0)
	written := 0
	for written < len(p) {
		c.writing.Store(time.Now().UnixNano())
		n, err := c.Conn.Write(p[written:min(written+writeChunk, len(p))])
		written += n
		if err != nil {
			return written, err
		}
	}
	return written, nil
}

// stalled reports whether a write has been in progress without progress
// for at least d at now.
func (c *Conn) stalled(now time.Time, d time.Duration) bool {
	w := c.writing.Load()
	return w != 0 && now.Sub(time.Unix(0, w)) >= d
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
			c.owner.release(c)
			return
		}
		_ = cw.CloseWrite()
		go c.drain(d)
	})
	return nil
}

// evict closes a connection that holds a slot but is idle in keep-alive,
// has not sent a complete request head yet, or is a stalled writer, at
// once and without a lingering close (there is no reply to protect, or
// none that the client takes), and releases its slot. A stalled write
// fails and the handler behind it ends.
// net/http, blocked in a read on it, sees the error and gives up the
// connection; its own Close is then a no-op. If the client's bytes are
// still unread on the socket (net/http had not read the partial head yet),
// the kernel answers the close with a reset instead of an end of stream;
// either way the client gets no reply.
func (c *Conn) evict() {
	c.closeOnce.Do(func() {
		_ = c.Conn.Close()
		c.owner.release(c)
	})
}

// evictable reports whether net/http last reported the connection as new
// (no complete request head yet) or idle between requests.
func (c *Conn) evictable() bool {
	st := http.ConnState(c.state.Load())
	return st == http.StateNew || st == http.StateIdle
}

func (c *Conn) drain(d time.Duration) {
	defer c.owner.release(c)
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
// connection cap (http.max_connections) and the per-source limit
// (http.max_connections_per_ip) on its listeners and lets shutdown wait
// for lingering closes.
//
// When the cap is reached, Accept does not block while there is a
// connection to give up: it closes the oldest connection that is idle in
// keep-alive or has not sent a complete request head yet (silent
// connections cannot lock other clients out) and accepts the new one; when
// there is none, it gives up the oldest connection whose write has made no
// progress for the write-stall time (a client that stopped reading a large
// reply), instead of letting it hold the slot until the write timeout.
// Only when every connection is busy with a request and making progress
// does Accept wait, and the client waits in the listen backlog meanwhile. A source over its limit is
// refused at once: the new connection is closed. Both cases are logged at
// Warn, at most once a minute each.
type Conns struct {
	sem     chan struct{} // nil: no cap
	perSrc  int           // 0: no per-source limit
	stall   time.Duration // write stall after which a capped connection may be given up
	proxies *Proxies
	log     *slog.Logger
	warn    limit.Sampler

	mu    sync.Mutex
	open  int
	idle  chan struct{} // closed while open == 0
	bySrc map[netip.Addr]int
	slots *list.List // *Conn holding a slot, oldest first
}

// ConnLimits configure NewConns.
type ConnLimits struct {
	// Max is the cap on connections accepted through the listeners at a
	// time (http.max_connections); <= 0 means no cap.
	Max int
	// PerSource is the cap per remote IP address
	// (http.max_connections_per_ip); <= 0 means no limit. Trusted proxies
	// are exempt.
	PerSource int
	// Proxies are the trusted reverse proxies (http.trusted_proxies).
	Proxies *Proxies
	// WriteStall is how long a write must have made no progress before a
	// full cap may give the connection up; 0 means DefaultWriteStall.
	WriteStall time.Duration
	// Log receives the warnings; nil means slog.Default().
	Log *slog.Logger
}

// NewConns returns a connection set with the given limits.
func NewConns(c ConnLimits) *Conns {
	s := &Conns{idle: make(chan struct{}), perSrc: max(c.PerSource, 0), stall: c.WriteStall, proxies: c.Proxies, log: c.Log,
		bySrc: map[netip.Addr]int{}, slots: list.New()}
	if s.log == nil {
		s.log = slog.Default()
	}
	if s.stall <= 0 {
		s.stall = DefaultWriteStall
	}
	close(s.idle)
	if c.Max > 0 {
		s.sem = make(chan struct{}, c.Max)
	}
	return s
}

// Proxies returns the trusted reverse proxies.
func (s *Conns) Proxies() *Proxies { return s.proxies }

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
// It does not count against the cap or the per-source limit.
func (s *Conns) Conn(c net.Conn, opt Options) *Conn {
	return s.wrap(c, opt, false, netip.Addr{}, false)
}

func (s *Conns) wrap(c net.Conn, opt Options, slot bool, peer netip.Addr, src bool) *Conn {
	wc := &Conn{Conn: c, opt: opt, owner: s, slot: slot, peer: peer, src: src}
	s.mu.Lock()
	if s.open == 0 {
		s.idle = make(chan struct{})
	}
	s.open++
	if slot {
		wc.elem = s.slots.PushBack(wc)
	}
	s.mu.Unlock()
	return wc
}

func (s *Conns) release(c *Conn) {
	s.mu.Lock()
	if c.elem != nil {
		s.slots.Remove(c.elem)
		c.elem = nil
	}
	if c.src {
		if s.bySrc[c.peer]--; s.bySrc[c.peer] <= 0 {
			delete(s.bySrc, c.peer)
		}
	}
	s.open--
	if s.open == 0 {
		close(s.idle)
	}
	s.mu.Unlock()
	if c.slot && s.sem != nil {
		<-s.sem
	}
}

// admit counts a new connection from peer against the per-source limit;
// false when the source already has its share. Trusted proxies and
// connections without an IP peer are not counted.
func (s *Conns) admit(peer netip.Addr, trusted bool) (counted, ok bool) {
	if s.perSrc <= 0 || trusted || !peer.IsValid() {
		return false, true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bySrc[peer] >= s.perSrc {
		return false, false
	}
	s.bySrc[peer]++
	return true, true
}

func (s *Conns) unadmit(peer netip.Addr) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bySrc[peer]--; s.bySrc[peer] <= 0 {
		delete(s.bySrc, peer)
	}
}

// oldestEvictable returns the oldest slot holder that is idle or has not
// sent a complete head, else the oldest whose write has stalled for the
// write-stall time (stalled reports which), or nil.
func (s *Conns) oldestEvictable() (victim *Conn, stalled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for e := s.slots.Front(); e != nil; e = e.Next() {
		if c := e.Value.(*Conn); c.evictable() {
			return c, false
		}
	}
	now := time.Now()
	for e := s.slots.Front(); e != nil; e = e.Next() {
		if c := e.Value.(*Conn); c.stalled(now, s.stall) {
			return c, true
		}
	}
	return nil, false
}

// evictRetry is how often a full cap without an evictable connection is
// checked again.
const evictRetry = 50 * time.Millisecond

// acquire takes a slot of the cap, evicting the oldest idle connection
// when there is none free; it waits only while every connection is busy.
func (s *Conns) acquire(done <-chan struct{}) error {
	if s.sem == nil {
		return nil
	}
	select {
	case s.sem <- struct{}{}:
		return nil
	default:
	}
	warned, warnedStall := false, false
	for {
		victim, stalled := s.oldestEvictable()
		if !warned {
			warned = true
			if ok, n := s.warn.Allow("cap", time.Now()); ok {
				s.log.Warn("connection cap reached (http.max_connections)", "cap", cap(s.sem),
					"evicting_idle", victim != nil && !stalled, "suppressed", n)
			}
		}
		if stalled && !warnedStall {
			warnedStall = true
			if ok, n := s.warn.Allow("stall", time.Now()); ok {
				s.log.Warn("connection cap reached: giving up a connection whose reply has not been read",
					"source", victim.peer.String(), "stalled_for", s.stall.String(), "suppressed", n)
			}
		}
		if victim != nil {
			victim.evict()
		}
		select {
		case s.sem <- struct{}{}:
			return nil
		case <-done:
			return net.ErrClosed
		case <-time.After(evictRetry):
		}
	}
}

// Listener wraps l: accepted connections are *Conn, counted against the
// cap and the per-source limit (see Conns).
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
	s := l.conns
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		peer := peerAddr(c.RemoteAddr())
		trusted := s.proxies.Contains(peer)
		counted, ok := s.admit(peer, trusted)
		if !ok {
			if ok, n := s.warn.Allow("source", time.Now()); ok {
				s.log.Warn("connection refused: per-source limit reached (http.max_connections_per_ip)",
					"source", peer.String(), "limit", s.perSrc, "suppressed", n)
			}
			_ = c.Close()
			continue
		}
		if err := s.acquire(l.done); err != nil {
			if counted {
				s.unadmit(peer)
			}
			_ = c.Close()
			return nil, err
		}
		opt := l.opt
		opt.Direct = opt.Direct && !trusted
		return s.wrap(c, opt, true, peer, counted), nil
	}
}

func (l *listener) Close() error {
	l.once.Do(func() { close(l.done) })
	return l.Listener.Close()
}

// ConnState is the http.Server ConnState hook: it records what net/http
// reports about each connection, so that the cap can tell idle and
// head-less connections from busy ones.
func ConnState(c net.Conn, st http.ConnState) {
	if wc, ok := c.(*Conn); ok {
		wc.state.Store(int32(st))
	}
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
