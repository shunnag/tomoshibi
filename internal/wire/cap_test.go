// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package wire

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// addrListener hands out accepted connections with the remote address
// taken from addrs, in accept order, so that one loopback test can play
// several client addresses (tests dial one connection at a time).
type addrListener struct {
	net.Listener
	addrs chan net.Addr
}

func (l *addrListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &addrConn{TCPConn: c.(*net.TCPConn), remote: <-l.addrs}, nil
}

type addrConn struct {
	*net.TCPConn
	remote net.Addr
}

func (c *addrConn) RemoteAddr() net.Addr { return c.remote }

// fakeAddrs starts a server whose connections appear to come from the
// addresses passed to dialFrom.
func fakeAddrs(t *testing.T, o serverOpts) (*testServer, func(ip string) net.Conn) {
	addrs := make(chan net.Addr, 256)
	o.wrap = func(l net.Listener) net.Listener { return &addrListener{Listener: l, addrs: addrs} }
	ts := startServer(t, o)
	return ts, func(ip string) net.Conn {
		addrs <- &net.TCPAddr{IP: net.ParseIP(ip), Port: 40000}
		return ts.dial(t)
	}
}

// closedWithoutAnswer reports whether the server closed c without sending
// anything within d. The close shows as the end of the stream or, when
// bytes the client sent were still unread on the server side, as a reset:
// the kernel answers the close of a socket with unread input with RST
// (Linux and macOS alike; Windows reports WSAECONNRESET or WSAECONNABORTED,
// as net/error_windows.go reads them). Which one a test sees depends on
// whether the server goroutine had read the partial head before the close;
// on a busy machine it may not have. A read timeout (still open) never
// counts.
func closedWithoutAnswer(c net.Conn, d time.Duration) bool {
	_ = c.SetReadDeadline(time.Now().Add(d))
	raw, err := io.ReadAll(c)
	var errno syscall.Errno
	reset := errors.Is(err, syscall.ECONNRESET) ||
		(runtime.GOOS == "windows" && errors.As(err, &errno) && (errno == 10054 || errno == 10053)) // WSAECONNRESET, WSAECONNABORTED
	return len(raw) == 0 && (err == nil || reset)
}

// waitStates waits until the connections holding a slot of s, oldest
// first, are in the given states as net/http reported them (ConnState).
// Tests use it instead of sleeping, so that a slow server goroutine on a
// busy machine cannot make a busy connection look new and evictable.
func waitStates(t *testing.T, s *Conns, want ...http.ConnState) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		got := slotStates(s)
		if slices.Equal(got, want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("connection states %v, want %v", got, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func slotStates(s *Conns) []http.ConnState {
	s.mu.Lock()
	defer s.mu.Unlock()
	var st []http.ConnState
	for e := s.slots.Front(); e != nil; e = e.Next() {
		st = append(st, http.ConnState(e.Value.(*Conn).state.Load()))
	}
	return st
}

// silent reports whether c is still open and unanswered after d.
func silent(c net.Conn, d time.Duration) bool {
	_ = c.SetReadDeadline(time.Now().Add(d))
	n, err := c.Read(make([]byte, 1))
	_ = c.SetReadDeadline(time.Now().Add(20 * time.Second))
	if ne, ok := err.(net.Error); ok && ne.Timeout() && n == 0 {
		return true
	}
	return false
}

func get(c net.Conn, path string) string {
	_, _ = io.WriteString(c, "GET "+path+" HTTP/1.1\r\nHost: a\r\n\r\n")
	raw, _ := io.ReadAll(c)
	return string(raw)
}

// TestSilentConnectionsCannotLockOut is the acceptance test of the
// connection-cap finding: one address that opens silent connections gets
// at most its per-source share, and connections that never send a
// complete head are given up, oldest first, when the cap is reached, so
// clients at other addresses are still served.
func TestSilentConnectionsCannotLockOut(t *testing.T) {
	t.Parallel()
	ts, dialFrom := fakeAddrs(t, serverOpts{direct: true, maxConns: 6, perSource: 4})
	var attacker []net.Conn
	for range 4 {
		c := dialFrom("192.0.2.66")
		_, _ = io.WriteString(c, "GET /api/v2/chan") // an incomplete head, then silence
		attacker = append(attacker, c)
	}
	for i := range 3 { // beyond the per-source share: refused at once
		if c := dialFrom("192.0.2.66"); !closedWithoutAnswer(c, 2*time.Second) {
			t.Fatalf("connection %d over the per-source limit was not refused", 5+i)
		}
	}
	// Two more silent connections from a second address fill the cap.
	for range 2 {
		c := dialFrom("198.51.100.7")
		attacker = append(attacker, c)
	}
	deadline := time.Now().Add(5 * time.Second)
	for ts.conns.Open() != 6 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	// A third address is served: the oldest silent connection gives way.
	for i := range 3 {
		r := parse(t, get(dialFrom("203.0.113.9"), "/api/v2/channels/"+strconv.Itoa(i+1)))
		if r.status != "HTTP/1.1 200 OK" {
			t.Fatalf("client %d at another address: %q", i, r.status)
		}
	}
	for i, c := range attacker[:3] {
		if !closedWithoutAnswer(c, 2*time.Second) {
			t.Errorf("silent connection %d was not given up", i)
		}
	}
	if !silent(attacker[3], 50*time.Millisecond) {
		t.Error("a younger silent connection was closed before the older ones")
	}
}

// TestCapWaitsForBusyConnections: a connection that is receiving a request
// body is never given up; with a cap of one a new client waits until it
// is done.
func TestCapWaitsForBusyConnections(t *testing.T) {
	t.Parallel()
	ts := startServer(t, serverOpts{direct: true, maxConns: 1})
	a := ts.dial(t)
	_, _ = io.WriteString(a, "POST /api/v2/channels/70001/data HTTP/1.1\r\nHost: a\r\nContent-Length: "+strconv.Itoa(len(body))+"\r\n\r\n"+body[:10])
	waitStates(t, ts.conns, http.StateActive) // net/http has read the head
	b := ts.dial(t)
	_, _ = io.WriteString(b, "GET /api/v2/channels/2 HTTP/1.1\r\nHost: a\r\n\r\n")
	if !silent(b, 300*time.Millisecond) {
		t.Fatal("second connection served beyond the cap while the first was busy")
	}
	_, _ = io.WriteString(a, body[10:])
	rawA, _ := io.ReadAll(a)
	_ = a.Close()
	rawB, _ := io.ReadAll(b)
	if ra, rb := parse(t, string(rawA)), parse(t, string(rawB)); ra.body != "HTTP/1.1 /api/v2/channels/70001/data  40" || rb.body != "HTTP/1.1 /api/v2/channels/2  0" {
		t.Errorf("a=%q b=%q", ra.body, rb.body)
	}
}

// TestCapEvictsIdleKeepAlive: a web UI connection idle in keep-alive gives
// way to a new client when the cap is reached; a busy one does not.
func TestCapEvictsIdleKeepAlive(t *testing.T) {
	t.Parallel()
	ts := startServer(t, serverOpts{direct: true, maxConns: 2})
	idle := ts.dial(t)
	_, _ = io.WriteString(idle, "GET /index.html HTTP/1.1\r\nHost: h\r\n\r\n")
	if n, err := idle.Read(make([]byte, 4096)); err != nil || n == 0 {
		t.Fatalf("UI request: %v", err)
	}
	busy := ts.dial(t)
	_, _ = io.WriteString(busy, "POST /api/v2/channels/70001/data HTTP/1.1\r\nHost: a\r\nContent-Length: "+strconv.Itoa(len(body))+"\r\n\r\n"+body[:5])
	waitStates(t, ts.conns, http.StateIdle, http.StateActive)
	if r := parse(t, get(ts.dial(t), "/api/v2/channels/3")); r.status != "HTTP/1.1 200 OK" {
		t.Fatalf("new client: %q", r.status)
	}
	if !closedWithoutAnswer(idle, 2*time.Second) {
		t.Error("idle keep-alive connection not given up")
	}
	_, _ = io.WriteString(busy, body[5:])
	raw, _ := io.ReadAll(busy)
	if r := parse(t, string(raw)); r.body != "HTTP/1.1 /api/v2/channels/70001/data  40" {
		t.Errorf("busy connection: %q", r.body)
	}
}

// TestCapEvictsStalledWriter: a client that stops reading a large reply
// holds its slot only until its write has made no progress for a few
// seconds; when the cap is reached it then gives way to a new client
// instead of holding the slot until the write timeout (security review:
// stalled writers).
func TestCapEvictsStalledWriter(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("x", 32<<20) // far beyond the socket buffers
	ui := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/big" {
			_, _ = io.WriteString(w, big)
			return
		}
		_, _ = io.WriteString(w, "small")
	})
	ts := startServer(t, serverOpts{direct: true, maxConns: 1, ui: ui})
	stalled := ts.dial(t)
	_, _ = io.WriteString(stalled, "GET /big HTTP/1.1\r\nHost: h\r\n\r\n") // and never read
	waitStates(t, ts.conns, http.StateActive)
	start := time.Now()
	c := ts.dial(t)
	_ = c.SetReadDeadline(time.Now().Add(20 * time.Second))
	_, _ = io.WriteString(c, "GET /small HTTP/1.1\r\nHost: h\r\nConnection: close\r\n\r\n")
	raw, _ := io.ReadAll(c)
	if !strings.HasPrefix(string(raw), "HTTP/1.1 200 OK") || !strings.HasSuffix(string(raw), "small") {
		t.Fatalf("new client after %v: %q", time.Since(start), raw)
	}
	if d := time.Since(start); d > 15*time.Second {
		t.Fatalf("new client served after %v", d)
	}
	_ = stalled.SetReadDeadline(time.Now().Add(5 * time.Second))
	n, _ := io.Copy(io.Discard, stalled)
	if n >= int64(len(big)) {
		t.Fatalf("the stalled connection received its whole reply (%d bytes)", n)
	}
}

// TestCapKeepsSlowReader: a client that reads a large reply slowly but
// steadily keeps its slot; once it stops reading, the next client is
// served after the write-stall time.
func TestCapKeepsSlowReader(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("x", 64<<20)
	ui := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/big" {
			_, _ = io.WriteString(w, big)
			return
		}
		_, _ = io.WriteString(w, "small")
	})
	ts := startServer(t, serverOpts{direct: true, maxConns: 1, ui: ui, writeStall: 2 * time.Second})
	reader := ts.dial(t)
	_, _ = io.WriteString(reader, "GET /big HTTP/1.1\r\nHost: h\r\n\r\n")
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 32<<10)
		for {
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
			}
			if _, err := reader.Read(buf); err != nil {
				return
			}
		}
	}()
	waitStates(t, ts.conns, http.StateActive)
	c := ts.dial(t)
	_, _ = io.WriteString(c, "GET /small HTTP/1.1\r\nHost: h\r\nConnection: close\r\n\r\n")
	if !silent(c, 3500*time.Millisecond) {
		t.Fatal("a reading client was given up")
	}
	close(stop)
	<-done
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	raw, _ := io.ReadAll(c)
	if !strings.HasSuffix(string(raw), "small") {
		t.Fatalf("new client after the reader stopped: %q", raw)
	}
}

// TestTrustedProxy: connections from a trusted proxy are exempt from the
// per-source limit and get no raw-space repair (forwarded traffic), and
// the client address of their requests is the right-most untrusted
// X-Forwarded-For hop.
func TestTrustedProxy(t *testing.T) {
	t.Parallel()
	proxies, err := ParseProxies([]string{"10.0.0.0/8", "192.0.2.1"})
	if err != nil {
		t.Fatal(err)
	}
	ts, dialFrom := fakeAddrs(t, serverOpts{direct: true, perSource: 2, proxies: proxies})
	var held []net.Conn
	for range 4 {
		c := dialFrom("10.1.2.3")
		_, _ = io.WriteString(c, "GET /api/v2/x")
		held = append(held, c)
	}
	for i, c := range held {
		if !silent(c, 30*time.Millisecond) {
			t.Fatalf("proxy connection %d refused", i)
		}
	}
	raw := get(dialFrom("10.1.2.3"), "/api/v2/channels/1/data?start=2026-11-30 00:00:00")
	if !strings.HasPrefix(raw, "HTTP/1.1 400 ") {
		t.Fatalf("raw space from a proxy: %q", raw)
	}
	c := dialFrom("192.0.2.1")
	_, _ = io.WriteString(c, "GET /api/v2/channels/1 HTTP/1.1\r\nHost: a\r\nX-Forwarded-For: 203.0.113.5, 198.51.100.20\r\nX-Forwarded-For: 10.9.9.9\r\n\r\n")
	_, _ = io.ReadAll(c)
	reqs := ts.stub.requests()
	if len(reqs) != 1 || reqs[0].Client != "198.51.100.20" {
		t.Fatalf("client address: %+v", reqs)
	}
	// An untrusted peer's own X-Forwarded-For is ignored.
	_ = get(dialFrom("198.51.100.30"), "/api/v2/channels/1")
	c = dialFrom("198.51.100.31")
	_, _ = io.WriteString(c, "GET /api/v2/channels/1 HTTP/1.1\r\nHost: a\r\nX-Forwarded-For: 203.0.113.5\r\n\r\n")
	_, _ = io.ReadAll(c)
	reqs = ts.stub.requests()
	if reqs[len(reqs)-1].Client != "198.51.100.31" {
		t.Fatalf("untrusted peer: client %q", reqs[len(reqs)-1].Client)
	}
}

func TestClientAddr(t *testing.T) {
	p, err := ParseProxies([]string{"10.0.0.0/8", "fd00::/8", "192.0.2.1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		remote string
		xff    []string
		want   string
	}{
		{"198.51.100.1:5000", nil, "198.51.100.1"},
		{"198.51.100.1:5000", []string{"203.0.113.9"}, "198.51.100.1"},
		{"10.0.0.2:5000", nil, "10.0.0.2"},
		{"10.0.0.2:5000", []string{"203.0.113.9"}, "203.0.113.9"},
		{"10.0.0.2:5000", []string{"1.1.1.1, 203.0.113.9, 10.0.0.7"}, "203.0.113.9"},
		{"10.0.0.2:5000", []string{"10.0.0.8, 10.0.0.7"}, "10.0.0.8"},
		{"10.0.0.2:5000", []string{"garbage, 203.0.113.9"}, "203.0.113.9"},
		{"10.0.0.2:5000", []string{"203.0.113.9, garbage"}, "10.0.0.2"},
		{"10.0.0.2:5000", []string{"[2001:db8::1]:443"}, "2001:db8::1"},
		{"[fd00::1]:5000", []string{"2001:db8::2"}, "2001:db8::2"},
		{"[::ffff:192.0.2.1]:5000", []string{"203.0.113.10:5555"}, "203.0.113.10"},
		{"in-process", []string{"203.0.113.9"}, "in-process"},
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = tc.remote
		for _, v := range tc.xff {
			r.Header.Add("X-Forwarded-For", v)
		}
		if got := p.ClientAddr(r); got != tc.want {
			t.Errorf("%s %q: %q, want %q", tc.remote, tc.xff, got, tc.want)
		}
	}
	if _, err := ParseProxies([]string{"10.0.0.0/33"}); err == nil {
		t.Error("bad prefix accepted")
	}
	var none *Proxies
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "10.0.0.2:1"
	r.Header.Set("X-Forwarded-For", "203.0.113.9")
	if got := none.ClientAddr(r); got != "10.0.0.2" {
		t.Errorf("no proxies: %q", got)
	}
}

// TestDispatchGuard: should an upgraded head ever reach the non-API side,
// its reply closes the connection.
func TestDispatchGuard(t *testing.T) {
	rest := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "ui") })
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "api") })
	h := Dispatch(api, rest)
	for _, upgraded := range []bool{false, true} {
		c := &Conn{head: HeadInfo{Proto: "HTTP/1.0", Upgraded: upgraded}}
		r := httptest.NewRequest(http.MethodGet, "/index.html", nil)
		r = r.WithContext(ConnContext(r.Context(), c))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if got := rec.Header().Get("Connection") == "close"; got != upgraded || rec.Body.String() != "ui" {
			t.Errorf("upgraded=%v: Connection %q, body %q", upgraded, rec.Header().Get("Connection"), rec.Body.String())
		}
	}
}
