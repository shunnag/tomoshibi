// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"errors"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
)

// TestErrorLogAtWarn: net/http's error log reaches the log at Warn, one
// line per kind of message and minute.
func TestErrorLogAtWarn(t *testing.T) {
	buf := &syncBuffer{}
	l := log.New(&errorLog{log: slog.New(slog.NewTextHandler(buf, nil))}, "", 0)
	for i := range 5 {
		l.Printf("http: TLS handshake error from 192.0.2.%d:5000: EOF", i)
	}
	l.Printf("http: Accept error: accept tcp [::]:80: accept4: too many open files; retrying in 5ms")
	out := buf.String()
	if strings.Count(out, "level=WARN") != 2 || strings.Count(out, "TLS handshake") != 1 || !strings.Contains(out, "too many open files") {
		t.Fatalf("log:\n%s", out)
	}
}

// TestPanicRecovered: a panicking handler is logged at Error with its stack
// and the connection is closed without an answer; a deliberate abort is
// passed on silently.
func TestPanicRecovered(t *testing.T) {
	var buf *syncBuffer
	for _, tc := range []struct {
		v      any
		logged bool
	}{{http.ErrAbortHandler, false}, {"boom", true}} {
		buf = &syncBuffer{}
		logger := slog.New(slog.NewTextHandler(buf, nil))
		h := recoverPanics(logger, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(tc.v) }))
		func() {
			defer func() {
				v := recover()
				if err, ok := v.(error); !ok || !errors.Is(err, http.ErrAbortHandler) {
					t.Errorf("%v: re-panicked with %v, want http.ErrAbortHandler", tc.v, v)
				}
			}()
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
		}()
		if got := strings.Contains(buf.String(), "level=ERROR"); got != tc.logged {
			t.Errorf("%v: logged %v:\n%s", tc.v, got, buf.String())
		}
	}
	if !strings.Contains(buf.String(), "panic=boom") || !strings.Contains(buf.String(), "stack=") {
		t.Errorf("log lacks the panic or the stack:\n%s", buf.String())
	}
	// Over a real connection: closed without an answer, nothing on the
	// server's error log.
	srv := httptest.NewUnstartedServer(recoverPanics(slog.New(slog.NewTextHandler(&syncBuffer{}, nil)), http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })))
	errBuf := &syncBuffer{}
	srv.Config.ErrorLog = log.New(errBuf, "", 0)
	srv.Start()
	defer srv.Close()
	if resp, err := http.Get(srv.URL); err == nil {
		_ = resp.Body.Close()
		t.Fatalf("got an answer: %s", resp.Status)
	}
	time.Sleep(50 * time.Millisecond)
	if errBuf.String() != "" {
		t.Errorf("net/http logged: %s", errBuf.String())
	}
}

// TestFailedKeyThrottleHTTP: over the full stack, a client address that
// sends ingest.failed_key_throttle wrong keys for a channel within a
// minute is logged, and its valid requests are still served (devices
// behind one NAT address share it); the client address comes from the
// connection (here the httptest RemoteAddr).
func TestFailedKeyThrottleHTTP(t *testing.T) {
	buf := &syncBuffer{}
	a, err := New(t.Context(), Options{DataDir: t.TempDir(), Logger: slog.New(slog.NewTextHandler(buf, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	setSetting(t, a, config.KeyIngestFailedKeyThrottle, 3)
	seedChannel(t, a)
	h := a.Handler()
	send := func(remote, key string) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v2/channels/70001/data", strings.NewReader(`{"writeKey":"`+key+`","d1":1}`))
		req.RemoteAddr = remote
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for i := range 3 {
		if code := send("192.0.2.9:4000", wrongKey); code != 403 {
			t.Fatalf("wrong key %d = %d", i, code)
		}
	}
	if code := send("192.0.2.9:4000", wrongKey); code != 403 {
		t.Fatalf("repeated wrong key = %d", code)
	}
	if code := send("192.0.2.9:4001", testWriteKey); code != 200 {
		t.Fatalf("valid key from a throttled address = %d, want 200", code)
	}
	if code := send("192.0.2.10:4000", testWriteKey); code != 200 {
		t.Fatalf("valid key from another address = %d", code)
	}
	if !strings.Contains(buf.String(), "repeated wrong keys") || !strings.Contains(buf.String(), "source=192.0.2.9") ||
		!strings.Contains(buf.String(), "channel=70001") {
		t.Fatalf("no warning:\n%s", buf.String())
	}
}

// TestTrustedProxyThrottleTCP: with http.trusted_proxies set, the
// failed-key throttle keys on the client named in X-Forwarded-For, not on
// the proxy's address, over the full stack; valid keys pass either way.
func TestTrustedProxyThrottleTCP(t *testing.T) {
	buf := &syncBuffer{}
	a, err := New(t.Context(), Options{DataDir: t.TempDir(), TrustedProxies: []string{"127.0.0.1", "::1"},
		Logger: slog.New(slog.NewTextHandler(buf, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	setSetting(t, a, config.KeyIngestFailedKeyThrottle, 3)
	seedChannel(t, a)
	addr := serveTCP(t, a)
	send := func(client, key string) string {
		b := `{"writeKey":"` + key + `","d1":1}`
		raw := rawExchange(t, addr, "POST /api/v2/channels/70001/data HTTP/1.1\r\nHost: a\r\nX-Forwarded-For: "+client+
			"\r\nContent-Length: "+strconv.Itoa(len(b))+"\r\n\r\n"+b)
		status, _, _ := strings.Cut(raw, "\r\n")
		return status
	}
	for i := range 3 {
		if s := send("203.0.113.5", wrongKey); s != "HTTP/1.1 403 Forbidden" {
			t.Fatalf("wrong key %d: %q", i, s)
		}
	}
	if s := send("203.0.113.5", testWriteKey); s != "HTTP/1.1 200 OK" {
		t.Fatalf("valid key of the throttled client: %q", s)
	}
	if s := send("203.0.113.6", testWriteKey); s != "HTTP/1.1 200 OK" {
		t.Fatalf("another client behind the same proxy: %q", s)
	}
	if !strings.Contains(buf.String(), "source=203.0.113.5") {
		t.Fatalf("the warning does not name the forwarded client:\n%s", buf.String())
	}
}
