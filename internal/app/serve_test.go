// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"context"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/compat-tests/runner/vector"
)

func newApp(t *testing.T, o Options) *App {
	t.Helper()
	o.DataDir = t.TempDir()
	a, err := New(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	return a
}

// roundTrip sends raw over c and reads until the server closes it.
func roundTrip(t *testing.T, c net.Conn, raw string) *vector.Response {
	t.Helper()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(c, raw); err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(c)
	if err != nil {
		t.Fatalf("read: %v (%q)", err, b)
	}
	r, err := vector.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	r.Closed = true
	return r
}

// TestServeConnRepairs drives the in-process path (ServeConn over
// vector.Pipe) with the heads net/http rejects or answers wrongly on its
// own (ADR 0001), and checks the transport invariants of the runner.
func TestServeConnRepairs(t *testing.T) {
	a := newApp(t, Options{})
	body := `{"writeKey":"a1b2c3d4e5f60718","d1":"1"}`
	cl := strconv.Itoa(len(body))
	for name, req := range map[string]string{
		"HTTP/1.0 without Host": "POST /api/v2/channels/70001/data HTTP/1.0\r\nContent-Length: " + cl + "\r\n\r\n" + body,
		"HTTP/1.1 without Host": "POST /api/v2/channels/70001/data HTTP/1.1\r\nContent-Length: " + cl + "\r\n\r\n" + body,
		"raw space":             "GET /api/v2/channels/70001/data?readKey=f0e1d2c3b4a59687&start=2026-11-30 00:00:00 HTTP/1.1\r\nHost: a\r\n\r\n",
		"absolute-form":         "POST http://ambidata.io/api/v2/channels/70001/data HTTP/1.0\r\nContent-Length: " + cl + "\r\n\r\n" + body,
		"leading slashes":       "GET //api/v2/channels/70001/data HTTP/1.1\r\nHost: a\r\n\r\n",
		"unknown path":          "GET /api/v2 HTTP/1.0\r\n\r\n",
	} {
		client, server := vector.Pipe()
		a.ServeConn(server)
		r := roundTrip(t, client, req)
		_ = client.Close()
		if errs := vector.CheckTransport(r); len(errs) > 0 {
			t.Errorf("%s: %v\n%q", name, errs, r.Raw)
		}
	}
}

// TestPreflightAmendedT10 covers the c12-cors preflight steps, which the
// transport-only runs cannot reach: 204, the CORS headers, no
// Content-Length and no body (SPEC T10 as amended).
func TestPreflightAmendedT10(t *testing.T) {
	a := newApp(t, Options{})
	for _, target := range []string{"/api/v2/channels/70001/data", "/api/v2/anything"} {
		client, server := vector.Pipe()
		a.ServeConn(server)
		r := roundTrip(t, client, "OPTIONS "+target+" HTTP/1.1\r\nHost: ambidata.io\r\nOrigin: http://example.invalid\r\nAccess-Control-Request-Method: POST\r\n\r\n")
		_ = client.Close()
		if errs := vector.CheckTransport(r); len(errs) > 0 {
			t.Errorf("%s: %v", target, errs)
		}
		want := map[string]string{
			"Access-Control-Allow-Origin":  "*",
			"Access-Control-Allow-Methods": "GET, POST, PUT, DELETE, OPTIONS",
			"Access-Control-Allow-Headers": "Content-Type",
			"Access-Control-Max-Age":       "86400",
		}
		for k, v := range want {
			if got, _ := r.Get(k); got != v {
				t.Errorf("%s: %s = %q, want %q", target, k, got, v)
			}
		}
		if r.StatusLine != "HTTP/1.1 204 No Content" || len(r.Body) != 0 || r.Count("Content-Length") != 0 || r.Count("Access-Control-Allow-Credentials") != 0 {
			t.Errorf("%s: %q", target, r.Raw)
		}
	}
}

// TestServeSlowSenderTCP is acceptance item 3 on the full stack over TCP:
// the head, a 30 ms pause, the body dribbled with 30 ms pauses and one
// 10 s pause; the first response byte arrives only after the last body
// byte was sent.
func TestServeSlowSenderTCP(t *testing.T) {
	if testing.Short() {
		t.Skip("10 s pause")
	}
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("loopback sockets unavailable: %v", err)
	}
	a := newApp(t, Options{})
	go func() { _ = a.Serve(ln) }()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	type first struct {
		at  time.Time
		raw []byte
	}
	got := make(chan first, 1)
	go func() {
		buf := make([]byte, 64<<10)
		var f first
		for {
			n, err := c.Read(buf)
			if n > 0 && f.raw == nil {
				f.at = time.Now()
			}
			f.raw = append(f.raw, buf[:n]...)
			if err != nil {
				got <- f
				return
			}
		}
	}()
	body := `{"writeKey":"a1b2c3d4e5f60718","d1":"5","d2":"6"}`
	_, _ = io.WriteString(c, "POST /api/v2/channels/70001/data HTTP/1.1\r\nHost: ambidata.io\r\nContent-Length: "+strconv.Itoa(len(body))+"\r\nContent-Type: application/json\r\n\r\n")
	time.Sleep(30 * time.Millisecond)
	var lastWrite time.Time
	for i := 0; i < len(body); i += 8 {
		lastWrite = time.Now()
		_, _ = io.WriteString(c, body[i:min(i+8, len(body))])
		switch {
		case i+8 >= len(body):
		case i == 16:
			time.Sleep(10 * time.Second)
		default:
			time.Sleep(30 * time.Millisecond)
		}
	}
	f := <-got
	if f.raw == nil {
		t.Fatal("no response")
	}
	if f.at.Before(lastWrite) {
		t.Errorf("response started %v before the last body byte", lastWrite.Sub(f.at))
	}
	r, err := vector.Parse(f.raw)
	if err != nil {
		t.Fatal(err)
	}
	r.Closed = true
	if errs := vector.CheckTransport(r); len(errs) > 0 {
		t.Errorf("%v\n%q", errs, f.raw)
	}
}

// TestShutdownWaitsForLingeringClose: Shutdown returns once the drains of
// closed connections have ended, even when a client keeps its side open.
func TestShutdownWaitsForLingeringClose(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("loopback sockets unavailable: %v", err)
	}
	a := newApp(t, Options{MaxConnections: 4})
	served := make(chan error, 1)
	go func() { served <- a.Serve(ln) }()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	_, _ = io.WriteString(c, "GET /api/v2/channels/70001 HTTP/1.1\r\nHost: a\r\n\r\n")
	raw, _ := io.ReadAll(c) // EOF arrives with the half-close; c stays open
	if !strings.HasPrefix(string(raw), "HTTP/1.1 ") {
		t.Fatalf("got %q", raw)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	if err := a.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 4*time.Second {
		t.Errorf("shutdown took %v", d)
	}
	if n := a.conns.Open(); n != 0 {
		t.Errorf("%d connections open after Shutdown", n)
	}
	if err := <-served; err != nil {
		t.Errorf("Serve: %v", err)
	}
}
