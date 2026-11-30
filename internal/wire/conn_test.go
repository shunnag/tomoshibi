// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package wire

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/compat"
)

// stub is a compat Server that records requests and describes them in its
// answer.
type stub struct {
	mu      sync.Mutex
	reqs    []compat.Request
	ctxErrs []error
	hold    chan struct{} // "hold" requests wait until it is closed
}

func (s *stub) Serve(ctx context.Context, r *compat.Request) compat.Response {
	if r.RawQuery == "wait" {
		time.Sleep(100 * time.Millisecond) // let net/http see a half-close
	}
	if r.RawQuery == "ctx" {
		select { // a read that waits for its context
		case <-ctx.Done():
			s.mu.Lock()
			s.reqs = append(s.reqs, *r)
			s.ctxErrs = append(s.ctxErrs, ctx.Err())
			s.mu.Unlock()
			return compat.Response{Abort: true}
		case <-time.After(5 * time.Second):
		}
	}
	s.mu.Lock()
	s.reqs = append(s.reqs, *r)
	s.ctxErrs = append(s.ctxErrs, ctx.Err())
	s.mu.Unlock()
	if r.RawQuery == "hold" {
		<-s.hold
	}
	switch {
	case r.Method == "OPTIONS":
		return compat.Preflight()
	case r.BodyTooLarge:
		return compat.Text(http.StatusRequestEntityTooLarge)
	case strings.HasPrefix(r.RawQuery, "big="):
		n, _ := strconv.Atoi(strings.TrimPrefix(r.RawQuery, "big="))
		return compat.Response{Status: 200, ContentType: compat.ContentTypeText, Body: bytes.Repeat([]byte("x"), n)}
	}
	body := fmt.Sprintf("%s %s %s %d", r.Proto, r.Path, r.RawQuery, len(r.Body))
	return compat.Response{Status: 200, ContentType: compat.ContentTypeText, Body: []byte(body)}
}

func (s *stub) requests() []compat.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]compat.Request(nil), s.reqs...)
}

type testServer struct {
	addr  string
	stub  *stub
	conns *Conns
	srv   *http.Server
}

type serverOpts struct {
	direct       bool
	maxBody      int64
	readTimeout  time.Duration
	writeTimeout time.Duration
	maxConns     int
	perSource    int
	proxies      *Proxies
	parseBudget  int64
	wrap         func(net.Listener) net.Listener
	ui           http.Handler // replaces the default non-API handler
	writeStall   time.Duration
}

// startServer runs the shipped composition of the wire layer (NewServer,
// Dispatch, HTTPHandler, Conns.Listener) on a loopback port.
func startServer(t *testing.T, o serverOpts) *testServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("loopback sockets unavailable: %v", err)
	}
	if o.maxBody == 0 {
		o.maxBody = 1 << 20
	}
	st := &stub{hold: make(chan struct{})}
	api := HTTPHandler(st, HandlerConfig{MaxBody: func() int64 { return o.maxBody }, ParseBudget: func() int64 { return o.parseBudget }, Proxies: o.proxies})
	var ui http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "ui %s host=%q", r.Proto, r.Host)
	})
	if o.ui != nil {
		ui = o.ui
	}
	ts := &testServer{addr: ln.Addr().String(), stub: st, conns: NewConns(ConnLimits{Max: o.maxConns, PerSource: o.perSource, Proxies: o.proxies, WriteStall: o.writeStall}),
		srv: NewServer(Dispatch(api, ui), ServerConfig{ReadTimeout: o.readTimeout, WriteTimeout: o.writeTimeout})}
	if o.wrap != nil {
		ln = o.wrap(ln)
	}
	go func() { _ = ts.srv.Serve(ts.conns.Listener(ln, Options{Direct: o.direct})) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = ts.srv.Shutdown(ctx)
		if err := ts.conns.Wait(ctx); err != nil {
			t.Errorf("lingering closes still open after shutdown: %d", ts.conns.Open())
		}
	})
	return ts
}

func (ts *testServer) dial(t *testing.T) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", ts.addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(20 * time.Second))
	return c
}

// exchange writes req and reads until the server closes the connection.
func (ts *testServer) exchange(t *testing.T, req string) string {
	t.Helper()
	c := ts.dial(t)
	if _, err := io.WriteString(c, req); err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(c)
	if err != nil {
		t.Fatalf("read: %v (got %q)", err, raw)
	}
	return string(raw)
}

type resp struct {
	interim []string
	status  string
	header  http.Header
	body    string
}

func parse(t *testing.T, raw string) resp {
	t.Helper()
	var r resp
	for {
		head, rest, ok := strings.Cut(raw, "\r\n\r\n")
		if !ok {
			t.Fatalf("incomplete response %q", raw)
		}
		lines := strings.Split(head, "\r\n")
		if strings.HasPrefix(lines[0], "HTTP/1.1 1") {
			r.interim = append(r.interim, lines[0])
			raw = rest
			continue
		}
		r.status, r.header, r.body = lines[0], http.Header{}, rest
		for _, l := range lines[1:] {
			k, v, _ := strings.Cut(l, ":")
			r.header.Add(k, strings.TrimSpace(v))
		}
		return r
	}
}

// checkFraming asserts the /api/v2 transport invariants (SPEC T3-T5, T9).
func checkFraming(t *testing.T, r resp) {
	t.Helper()
	if !strings.HasPrefix(r.status, "HTTP/1.1 ") {
		t.Errorf("status line %q", r.status)
	}
	if r.header.Get("Connection") != "close" || r.header.Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("headers %v", r.header)
	}
	if !strings.HasPrefix(r.status, "HTTP/1.1 204") {
		if n, err := strconv.Atoi(r.header.Get("Content-Length")); err != nil || n != len(r.body) || len(r.header["Content-Length"]) != 1 {
			t.Errorf("Content-Length %v for %d body bytes", r.header["Content-Length"], len(r.body))
		}
	}
	for _, h := range []string{"Transfer-Encoding", "Content-Encoding", "Location", "Server"} {
		if r.header.Get(h) != "" {
			t.Errorf("forbidden header %s", h)
		}
	}
}

const body = `{"writeKey":"a1b2c3d4e5f60718","d1":"1"}`

func TestRepairedRequestsOverTCP(t *testing.T) {
	t.Parallel()
	ts := startServer(t, serverOpts{direct: true})
	cl := strconv.Itoa(len(body))
	tests := []struct {
		name, req, want string
	}{
		{"HTTP/1.0 without Host",
			"POST /api/v2/channels/70001/data HTTP/1.0\r\nContent-Length: " + cl + "\r\n\r\n" + body,
			"HTTP/1.0 /api/v2/channels/70001/data  40"},
		{"HTTP/1.0 with Expect",
			"POST /api/v2/channels/70001/data HTTP/1.0\r\nHost: a\r\nExpect: 100-continue\r\nContent-Length: " + cl + "\r\n\r\n" + body,
			"HTTP/1.0 /api/v2/channels/70001/data  40"},
		{"HTTP/1.1 without Host",
			"POST /api/v2/channels/70001/data HTTP/1.1\r\nContent-Length: " + cl + "\r\n\r\n" + body,
			"HTTP/1.1 /api/v2/channels/70001/data  40"},
		{"absolute-form without Host",
			"POST http://ambidata.io/api/v2/channels/70001/data HTTP/1.1\r\nContent-Length: " + cl + "\r\n\r\n" + body,
			"HTTP/1.1 /api/v2/channels/70001/data  40"},
		{"raw spaces",
			"GET /api/v2/channels/70001/data?readKey=k&start=2026-11-30 00:00:00 HTTP/1.1\r\nHost: a\r\n\r\n",
			"HTTP/1.1 /api/v2/channels/70001/data readKey=k&start=2026-11-30%2000:00:00 0"},
		{"bare LF",
			"POST /api/v2/channels/70001/data HTTP/1.1\nHost: a\nContent-Length: " + cl + "\n\n" + body,
			"HTTP/1.1 /api/v2/channels/70001/data  40"},
		{"empty line first",
			"\r\nGET /api/v2/channels/?userKey=u&devKey=AA:BB HTTP/1.1\r\nHost: a\r\n\r\n",
			"HTTP/1.1 /api/v2/channels/ userKey=u&devKey=AA:BB 0"},
		{"unknown Expect",
			"POST /api/v2/channels/70001/data HTTP/1.1\r\nHost: a\r\nExpect: foo\r\nContent-Length: " + cl + "\r\n\r\n" + body,
			"HTTP/1.1 /api/v2/channels/70001/data  40"},
		{"two Host fields",
			"GET /api/v2/channels/1 HTTP/1.1\r\nHost: a\r\nHost: b\r\n\r\n",
			"HTTP/1.1 /api/v2/channels/1  0"},
		{"leading slashes reach the api handler (no route: body not read)",
			"POST //api/v2/channels/70001/data HTTP/1.1\r\nHost: a\r\nContent-Length: " + cl + "\r\n\r\n" + body,
			"HTTP/1.1 //api/v2/channels/70001/data  0"},
		{"chunked body",
			"POST /api/v2/channels/70001/data HTTP/1.1\r\nHost: a\r\nTransfer-Encoding: chunked\r\n\r\n5\r\nhello\r\n0\r\n\r\n",
			"HTTP/1.1 /api/v2/channels/70001/data  5"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := parse(t, ts.exchange(t, tt.req))
			checkFraming(t, r)
			if r.status != "HTTP/1.1 200 OK" || r.body != tt.want || len(r.interim) != 0 {
				t.Errorf("got %q %q (interim %v), want body %q", r.status, r.body, r.interim, tt.want)
			}
		})
	}
}

func TestPreflightHasNoContentLength(t *testing.T) {
	t.Parallel()
	ts := startServer(t, serverOpts{direct: true})
	r := parse(t, ts.exchange(t, "OPTIONS /api/v2/channels/70001/data HTTP/1.1\r\nHost: a\r\nOrigin: http://example.invalid\r\n\r\n"))
	checkFraming(t, r)
	if r.status != "HTTP/1.1 204 No Content" || r.body != "" || r.header["Content-Length"] != nil ||
		r.header.Get("Access-Control-Allow-Methods") != "GET, POST, PUT, DELETE, OPTIONS" {
		t.Errorf("preflight: %q %v %q", r.status, r.header, r.body)
	}
}

func TestRawSpaceOnlyOnDirectListener(t *testing.T) {
	t.Parallel()
	ts := startServer(t, serverOpts{direct: false})
	raw := ts.exchange(t, "GET /api/v2/channels/1/data?start=2026-11-30 00:00:00 HTTP/1.1\r\nHost: a\r\n\r\n")
	if !strings.HasPrefix(raw, "HTTP/1.1 400 ") || len(ts.stub.requests()) != 0 {
		t.Errorf("non-direct listener: %q", raw)
	}
}

func TestExpectContinue(t *testing.T) {
	t.Parallel()
	ts := startServer(t, serverOpts{direct: true})
	for _, tc := range []struct {
		version string
		interim int
	}{{"HTTP/1.1", 1}, {"HTTP/1.0", 0}} {
		c := ts.dial(t)
		_, _ = io.WriteString(c, "POST /api/v2/channels/70001/data "+tc.version+"\r\nHost: a\r\nExpect: 100-continue\r\nContent-Length: "+strconv.Itoa(len(body))+"\r\n\r\n")
		// Wait for the interim answer (or 300 ms) before sending the body,
		// as curl does.
		buf := make([]byte, 64)
		_ = c.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		n, _ := c.Read(buf)
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
		_, _ = io.WriteString(c, body)
		rest, _ := io.ReadAll(c)
		r := parse(t, string(buf[:n])+string(rest))
		checkFraming(t, r)
		if len(r.interim) != tc.interim || r.status != "HTTP/1.1 200 OK" {
			t.Errorf("%s: interim %v, status %q", tc.version, r.interim, r.status)
		}
	}
}

func TestHeadTooLarge(t *testing.T) {
	t.Parallel()
	ts := startServer(t, serverOpts{direct: true})
	big := "GET /api/v2/channels/1 HTTP/1.1\r\nHost: a\r\nX-Pad: " + strings.Repeat("x", MaxHeadBytes) + "\r\n\r\n"
	r := parse(t, ts.exchange(t, big))
	checkFraming(t, r)
	if r.status != "HTTP/1.1 431 Request Header Fields Too Large" || len(ts.stub.requests()) != 0 {
		t.Errorf("got %q", r.status)
	}
	// A head just inside the limit is served.
	pad := MaxHeadBytes - len("GET /api/v2/channels/1 HTTP/1.1\r\nHost: a\r\nX-Pad: \r\n\r\n")
	ok := "GET /api/v2/channels/1 HTTP/1.1\r\nHost: a\r\nX-Pad: " + strings.Repeat("x", pad) + "\r\n\r\n"
	if r := parse(t, ts.exchange(t, ok)); r.status != "HTTP/1.1 200 OK" {
		t.Errorf("head of exactly %d bytes: %q", len(ok), r.status)
	}
}

func TestHeadByteByByte(t *testing.T) {
	t.Parallel()
	ts := startServer(t, serverOpts{direct: true})
	c := ts.dial(t)
	req := "POST /api/v2/channels/70001/data HTTP/1.0\r\nContent-Length: " + strconv.Itoa(len(body)) + "\r\n\r\n" + body
	for i := range len(req) {
		if _, err := c.Write([]byte{req[i]}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	raw, _ := io.ReadAll(c)
	if r := parse(t, string(raw)); r.status != "HTTP/1.1 200 OK" || r.body != "HTTP/1.0 /api/v2/channels/70001/data  40" {
		t.Errorf("got %q %q", r.status, r.body)
	}
}

// TestBodyTooLarge: a declared body over the limit is answered 413 without
// reading it and without "100 Continue"; the client, still writing, reads
// the complete reply (lingering close, no reset).
func TestBodyTooLarge(t *testing.T) {
	t.Parallel()
	ts := startServer(t, serverOpts{direct: true, maxBody: 1024})
	for _, expect := range []string{"", "Expect: 100-continue\r\n"} {
		c := ts.dial(t)
		size := 4 << 20
		head := "POST /api/v2/channels/70001/data HTTP/1.1\r\nHost: a\r\n" + expect + "Content-Length: " + strconv.Itoa(size) + "\r\n\r\n"
		go func() {
			_, _ = io.WriteString(c, head)
			chunk := bytes.Repeat([]byte("x"), 64<<10)
			for sent := 0; sent < size; sent += len(chunk) {
				if _, err := c.Write(chunk); err != nil {
					return
				}
			}
		}()
		raw, err := io.ReadAll(c)
		if err != nil {
			t.Fatalf("read: %v after %q", err, raw)
		}
		r := parse(t, string(raw))
		checkFraming(t, r)
		if r.status != "HTTP/1.1 413 Request Entity Too Large" || r.body != "Payload Too Large" || len(r.interim) != 0 {
			t.Errorf("expect=%q: %q %q interim %v", expect, r.status, r.body, r.interim)
		}
	}
	for _, req := range ts.stub.requests() {
		if !req.BodyTooLarge || len(req.Body) != 0 {
			t.Errorf("handler saw %+v", req)
		}
	}
}

// TestLingeringClose: the client sees the end of the response at once
// (half-close) even while it keeps the connection open and sends trailing
// bytes; the server closes the socket after the drain.
func TestLingeringClose(t *testing.T) {
	t.Parallel()
	ts := startServer(t, serverOpts{direct: true})
	c := ts.dial(t)
	start := time.Now()
	req := "POST /api/v2/channels/70001/data HTTP/1.1\r\nHost: a\r\nContent-Length: " + strconv.Itoa(len(body)) + "\r\n\r\n" + body
	_, _ = io.WriteString(c, req+"\r\n\r\n"+strings.Repeat("trailing junk ", 4096))
	raw, err := io.ReadAll(c)
	if err != nil {
		t.Fatalf("read: %v (%q)", err, raw)
	}
	if time.Since(start) > time.Second {
		t.Errorf("end of response seen after %v", time.Since(start))
	}
	r := parse(t, string(raw))
	checkFraming(t, r)
	if r.status != "HTTP/1.1 200 OK" {
		t.Errorf("got %q", r.status)
	}
	// The client keeps its side open: the server closes after the drain.
	deadline := time.Now().Add(DefaultLinger + 2*time.Second)
	for ts.conns.Open() > 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if n := ts.conns.Open(); n != 0 {
		t.Errorf("%d connections still open after the linger time", n)
	}
}

// TestReadTimeoutDropsStalledBody: the read deadline set for the head also
// bounds the body; a stalled body is never answered (SPEC T17).
func TestReadTimeoutDropsStalledBody(t *testing.T) {
	t.Parallel()
	ts := startServer(t, serverOpts{direct: true, readTimeout: 300 * time.Millisecond})
	c := ts.dial(t)
	start := time.Now()
	_, _ = io.WriteString(c, "POST /api/v2/channels/70001/data HTTP/1.1\r\nHost: a\r\nContent-Length: 40\r\n\r\n{\"writeKey\"")
	raw, _ := io.ReadAll(c)
	if len(raw) != 0 {
		t.Errorf("answered a stalled body: %q", raw)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("connection dropped after %v", d)
	}
	if n := len(ts.stub.requests()); n != 0 {
		t.Errorf("handler called %d times", n)
	}
	// A stalled head is dropped the same way: the repair reads it under
	// net/http's deadline.
	c2 := ts.dial(t)
	start = time.Now()
	_, _ = io.WriteString(c2, "POST /api/v2/channels/70001/data HTTP/1.0\r\nContent-Le")
	if raw, _ := io.ReadAll(c2); len(raw) != 0 || time.Since(start) > 5*time.Second {
		t.Errorf("stalled head: %q after %v", raw, time.Since(start))
	}
}

// TestSlowSender: header, 30 ms pause, the body in 4-byte writes with 30 ms
// pauses and one 10 s pause; the answer arrives only after the last byte
// and the handler sees the complete body (SPEC T17, Appendix C item 15).
func TestSlowSender(t *testing.T) {
	if testing.Short() {
		t.Skip("10 s pause")
	}
	t.Parallel()
	ts := startServer(t, serverOpts{direct: true})
	c := ts.dial(t)
	firstByte := make(chan time.Time, 1)
	var raw []byte
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buf := make([]byte, 4096)
		for {
			n, err := c.Read(buf)
			if n > 0 && raw == nil {
				firstByte <- time.Now()
			}
			raw = append(raw, buf[:n]...)
			if err != nil {
				return
			}
		}
	}()
	_, _ = io.WriteString(c, "POST /api/v2/channels/70001/data HTTP/1.1\r\nHost: a\r\nContent-Length: "+strconv.Itoa(len(body))+"\r\n\r\n")
	time.Sleep(30 * time.Millisecond)
	var lastWrite time.Time // just before the last body byte is written
	for i := 0; i < len(body); i += 4 {
		lastWrite = time.Now()
		_, _ = io.WriteString(c, body[i:min(i+4, len(body))])
		switch {
		case i+4 >= len(body):
		case i == 16:
			time.Sleep(10 * time.Second)
		default:
			time.Sleep(30 * time.Millisecond)
		}
	}
	<-readDone
	select {
	case fb := <-firstByte:
		if fb.Before(lastWrite) {
			t.Errorf("response started %v before the last body byte", lastWrite.Sub(fb))
		}
	default:
		t.Fatal("no response")
	}
	r := parse(t, string(raw))
	checkFraming(t, r)
	if r.status != "HTTP/1.1 200 OK" || r.body != "HTTP/1.1 /api/v2/channels/70001/data  40" {
		t.Errorf("got %q %q", r.status, r.body)
	}
}

// TestHalfClosingClient: a client that shuts down its write side after the
// request (send, half-close, read) is served with a live context.
func TestHalfClosingClient(t *testing.T) {
	t.Parallel()
	ts := startServer(t, serverOpts{direct: true})
	c := ts.dial(t)
	_, _ = io.WriteString(c, "POST /api/v2/channels/70001/data?wait HTTP/1.0\r\nContent-Length: "+strconv.Itoa(len(body))+"\r\n\r\n"+body)
	if err := c.(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(c)
	r := parse(t, string(raw))
	checkFraming(t, r)
	if r.body != "HTTP/1.0 /api/v2/channels/70001/data wait 40" {
		t.Errorf("got %q %q", r.status, r.body)
	}
	ts.stub.mu.Lock()
	defer ts.stub.mu.Unlock()
	if len(ts.stub.ctxErrs) != 1 || ts.stub.ctxErrs[0] != nil {
		t.Errorf("handler context: %v", ts.stub.ctxErrs)
	}
}

// TestKeepAliveOutsideAPI: UI requests keep the connection; an /api/v2
// request on the same connection closes it.
func TestKeepAliveOutsideAPI(t *testing.T) {
	t.Parallel()
	ts := startServer(t, serverOpts{direct: true})
	c := ts.dial(t)
	buf := make([]byte, 4096)
	for i := range 2 {
		_, _ = io.WriteString(c, "GET /index.html HTTP/1.1\r\nHost: h\r\n\r\n")
		n, err := c.Read(buf)
		if err != nil || !strings.Contains(string(buf[:n]), "ui HTTP/1.1 host=\"h\"") || strings.Contains(string(buf[:n]), "Connection: close") {
			t.Fatalf("UI request %d: %q %v", i, buf[:n], err)
		}
	}
	_, _ = io.WriteString(c, "GET /api/v2/channels/1 HTTP/1.1\r\nHost: h\r\n\r\n")
	raw, _ := io.ReadAll(c)
	r := parse(t, string(raw))
	checkFraming(t, r)
	// An HTTP/1.1 UI request without Host is served too (empty Host).
	if raw := ts.exchange(t, "GET / HTTP/1.1\r\nConnection: close\r\n\r\n"); !strings.Contains(raw, "ui HTTP/1.1 host=\"\"") {
		t.Errorf("UI without Host: %q", raw)
	}
}

// TestWriteDeadlineSlowReader: a client that never reads its reply loses
// the connection once the write deadline passes, and its connection slot
// is released (SPEC A5). Without the deadline the server's write would
// block for as long as the client keeps the connection open.
func TestWriteDeadlineSlowReader(t *testing.T) {
	t.Parallel()
	const wt = 300 * time.Millisecond
	ts := startServer(t, serverOpts{direct: true, writeTimeout: wt})
	const size = 32 << 20 // far more than the loopback socket buffers hold
	c := ts.dial(t)
	start := time.Now()
	if _, err := io.WriteString(c, "GET /api/v2/channels/70001/data?big="+strconv.Itoa(size)+" HTTP/1.1\r\nHost: a\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	// Read nothing; wait for the server to give up and close (the
	// lingering close then drains for DefaultLinger).
	deadline := start.Add(wt + DefaultLinger + 5*time.Second)
	for len(ts.stub.requests()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the request never reached the handler")
		}
		time.Sleep(5 * time.Millisecond)
	}
	for ts.conns.Open() != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("connection still open %v after the request: the reply write never timed out", time.Since(start))
		}
		time.Sleep(20 * time.Millisecond)
	}
	if took := time.Since(start); took < wt {
		t.Fatalf("connection released after %v, before the write timeout %v", took, wt)
	}
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	got, _ := io.Copy(io.Discard, c) // what the socket buffers held; reset or EOF ends it
	if got >= size {
		t.Fatalf("client received the whole %d-byte reply although it never read in time", got)
	}
}

// TestWriteDeadlineAfterSlowBody: the write deadline counts from the start
// of the reply, not from the request head, so a sender that pauses inside
// its body for longer than the write timeout (but within the read
// timeout, SPEC T17) still gets its answer.
func TestWriteDeadlineAfterSlowBody(t *testing.T) {
	t.Parallel()
	const wt = 200 * time.Millisecond
	ts := startServer(t, serverOpts{direct: true, writeTimeout: wt, readTimeout: 5 * time.Second})
	c := ts.dial(t)
	body := strings.Repeat("y", 10)
	if _, err := io.WriteString(c, "POST /api/v2/channels/70001/data?big=200000 HTTP/1.1\r\nHost: a\r\nContent-Length: 10\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(4 * wt)
	if _, err := io.WriteString(c, body); err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(c)
	if err != nil {
		t.Fatalf("read: %v after %d bytes", err, len(raw))
	}
	r := parse(t, string(raw))
	checkFraming(t, r)
	if r.status != "HTTP/1.1 200 OK" || len(r.body) != 200000 {
		t.Fatalf("got %q with a %d-byte body", r.status, len(r.body))
	}
}

// TestBodyReadOnlyForBodyRoutes: GET, DELETE, OPTIONS and unknown routes
// are answered without reading (buffering) their bodies; the ingest routes
// and PUT get theirs (decision: the wire layer reads a body only for the
// routes that take one).
func TestBodyReadOnlyForBodyRoutes(t *testing.T) {
	t.Parallel()
	ts := startServer(t, serverOpts{direct: true})
	payload := strings.Repeat("z", 1000)
	for _, tc := range []struct {
		method, path string
		read         bool
	}{
		{"GET", "/api/v2/channels/70001/data", false},
		{"DELETE", "/api/v2/channels/70001/data", false},
		{"GET", "/api/v2/channels/70001", false},
		{"POST", "/api/v2/unknown", false},
		{"PATCH", "/api/v2/channels/70001/data", false},
		{"POST", "/api/v2/channels/70001/data", true},
		{"POST", "/api/v2/channels/70001/dataarray", true},
		{"POST", "/api/v2/channels/70001/urldataarray/", true},
		{"PUT", "/api/v2/channels/70001/data", true},
	} {
		r := parse(t, ts.exchange(t, tc.method+" "+tc.path+" HTTP/1.1\r\nHost: a\r\nContent-Length: 1000\r\n\r\n"+payload))
		checkFraming(t, r)
		want := "0"
		if tc.read {
			want = "1000"
		}
		if !strings.HasSuffix(r.body, " "+want) {
			t.Errorf("%s %s: handler saw %q, want a body of %s bytes", tc.method, tc.path, r.body, want)
		}
	}
}

// TestParseBudget: while the budget is spent, a further body waits; once
// the read timeout has passed since it arrived it is closed without an
// answer, and a request that fits once the budget is free is served.
func TestParseBudget(t *testing.T) {
	t.Parallel()
	ts := startServer(t, serverOpts{direct: true, parseBudget: 50, readTimeout: 400 * time.Millisecond})
	post := func(query string) net.Conn {
		c := ts.dial(t)
		_, _ = io.WriteString(c, "POST /api/v2/channels/70001/data?"+query+" HTTP/1.1\r\nHost: a\r\nContent-Length: 40\r\n\r\n"+strings.Repeat("b", 40))
		return c
	}
	a := post("hold") // holds 40 of 50 bytes until released
	deadline := time.Now().Add(5 * time.Second)
	for len(ts.stub.requests()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	start := time.Now()
	b := post("x") // needs 40 more: waits, then is dropped
	raw, _ := io.ReadAll(b)
	if len(raw) != 0 {
		t.Fatalf("request beyond the budget answered: %q", raw)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("waiter dropped after %v", d)
	}
	close(ts.stub.hold)
	if r := parse(t, func() string { raw, _ := io.ReadAll(a); return string(raw) }()); r.status != "HTTP/1.1 200 OK" {
		t.Fatalf("holder: %q", r.status)
	}
	if r := parse(t, func() string { raw, _ := io.ReadAll(post("y")); return string(raw) }()); r.body != "HTTP/1.1 /api/v2/channels/70001/data y 40" {
		t.Fatalf("after release: %q", r.body)
	}
	if n := len(ts.stub.requests()); n != 2 {
		t.Fatalf("handler called %d times, want 2 (the dropped request never reaches it)", n)
	}
}

// TestReadContextEndsWithClient: a read (GET) whose client goes away has
// its context cancelled and is closed without an answer; the write routes
// keep a live context (TestHalfClosingClient).
func TestReadContextEndsWithClient(t *testing.T) {
	t.Parallel()
	ts := startServer(t, serverOpts{direct: true})
	c := ts.dial(t)
	_, _ = io.WriteString(c, "GET /api/v2/channels/70001/data?ctx HTTP/1.1\r\nHost: a\r\n\r\n")
	if err := c.(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	raw, _ := io.ReadAll(c)
	if len(raw) != 0 || time.Since(start) > 3*time.Second {
		t.Fatalf("got %q after %v", raw, time.Since(start))
	}
	ts.stub.mu.Lock()
	defer ts.stub.mu.Unlock()
	if len(ts.stub.ctxErrs) != 1 || ts.stub.ctxErrs[0] == nil {
		t.Fatalf("handler context: %v", ts.stub.ctxErrs)
	}
}

// TestStalledBodiesDoNotHoldBudget: connections that declare large bodies
// and then go silent hold no part of the parse budget, so a small ingest
// from another client is served at once (the budget is reserved only for
// bodies that have arrived).
func TestStalledBodiesDoNotHoldBudget(t *testing.T) {
	t.Parallel()
	ts := startServer(t, serverOpts{direct: true, parseBudget: 100, readTimeout: 3 * time.Second})
	for range 8 {
		c := ts.dial(t)
		_, _ = io.WriteString(c, "POST /api/v2/channels/70001/data HTTP/1.1\r\nHost: a\r\nContent-Length: 1000\r\n\r\n{\"writeKey\"")
	}
	time.Sleep(100 * time.Millisecond)
	start := time.Now()
	c := ts.dial(t)
	_, _ = io.WriteString(c, "POST /api/v2/channels/70001/data HTTP/1.1\r\nHost: a\r\nContent-Length: 40\r\n\r\n"+body)
	raw, _ := io.ReadAll(c)
	if r := parse(t, string(raw)); r.status != "HTTP/1.1 200 OK" || time.Since(start) > time.Second {
		t.Fatalf("small ingest behind stalled bodies: %q after %v", r.status, time.Since(start))
	}
}
