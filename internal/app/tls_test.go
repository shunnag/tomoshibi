// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"bytes"
	"crypto/tls"
	"io"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/compat-tests/runner/vector"
	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
	"github.com/shunnag/tomoshibi/internal/tlsx"
)

// tlsTestApp serves one App on a plain and a TLS listener (self-signed
// mode, redirect and HSTS on), with a channel and an administrator.
func tlsTestApp(t *testing.T) (a *App, plain, secure string) {
	t.Helper()
	dir := t.TempDir()
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	ts, err := tlsx.New(tlsx.Config{Mode: tlsx.ModeSelfSigned, Domains: []string{"localhost", "127.0.0.1"}, DataDir: dir,
		RedirectUI: true, HSTS: true, Log: quiet})
	if err != nil {
		t.Fatal(err)
	}
	params := auth.Params{MemoryKiB: 64, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32}
	a, err = New(t.Context(), Options{DataDir: dir, Logger: quiet, TLS: ts, PasswordParams: params})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	now := time.Now()
	u, err := a.Store.Users().Create(t.Context(), store.UserCreate{ID: 70001, Email: "owner70001@example.invalid", UserKey: "0a1b2c3d4e5f607182",
		Role: domain.RoleAdmin, State: domain.UserActive, PasswordHash: auth.HashPassword("correct horse battery", params), Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.Store.Channels().Create(t.Context(), store.ChannelCreate{ID: 70001, UserID: u.ID, WriteKey: "a1b2c3d4e5f60718", ReadKey: "f0e1d2c3b4a59687", Now: now}); err != nil {
		t.Fatal(err)
	}
	pl, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("loopback sockets unavailable: %v", err)
	}
	tl, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = a.Serve(pl) }()
	go func() { _ = a.Serve(ts.Listener(tl)) }()
	return a, pl.Addr().String(), tl.Addr().String()
}

var dateLine = regexp.MustCompile("(?m)^Date: [^\r]*\r\n")

// tlsExchange sends raw on a new connection (TLS when secure) and returns
// everything the server writes until it closes, without the Date line.
func tlsExchange(t *testing.T, addr string, secure bool, raw string) []byte {
	t.Helper()
	var c net.Conn
	var err error
	if secure {
		c, err = tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // self-signed test listener
	} else {
		c, err = net.Dial("tcp", addr)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(c, raw); err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(c)
	if err != nil {
		t.Fatalf("read: %v (%q)", err, b)
	}
	return dateLine.ReplaceAll(b, nil)
}

// TestDeviceAPIOverTLS: /api/v2 over the TLS listener answers byte for
// byte as over plain HTTP (the head repair runs on the plaintext side),
// and never redirects or sends HSTS.
func TestDeviceAPIOverTLS(t *testing.T) {
	_, plain, secure := tlsTestApp(t)
	body := `{"writeKey":"a1b2c3d4e5f60718","d1":1}`
	cl := strconv.Itoa(len(body))
	for name, raw := range map[string]string{
		"ingest":                "POST /api/v2/channels/70001/data HTTP/1.1\r\nHost: a\r\nContent-Type: application/json\r\nContent-Length: " + cl + "\r\n\r\n" + body,
		"HTTP/1.0 without Host": "POST /api/v2/channels/70001/data HTTP/1.0\r\nContent-Type: application/json\r\nContent-Length: " + cl + "\r\n\r\n" + body,
		"raw space in target":   "GET /api/v2/channels/70001/data?readKey=f0e1d2c3b4a59687&start=2026-11-30 00:00:00 HTTP/1.1\r\nHost: a\r\n\r\n",
		"wrong key":             "POST /api/v2/channels/70001/data HTTP/1.1\r\nHost: a\r\nContent-Type: application/json\r\nContent-Length: 28\r\n\r\n{\"writeKey\":\"wrong\",\"d1\":1}  ",
		"unknown channel":       "GET //api/v2/channels/70009/data?n=1 HTTP/1.1\r\nHost: a\r\n\r\n",
		"preflight":             "OPTIONS /api/v2/channels/70001/data HTTP/1.1\r\nHost: a\r\nOrigin: http://example.org\r\nAccess-Control-Request-Method: POST\r\n\r\n",
	} {
		p := tlsExchange(t, plain, false, raw)
		s := tlsExchange(t, secure, true, raw)
		if !bytes.Equal(p, s) {
			t.Errorf("%s: plain and TLS differ\nplain %q\ntls   %q", name, p, s)
		}
		r, err := vector.Parse(s)
		if err != nil {
			t.Fatalf("%s: %v %q", name, err, s)
		}
		r.Closed = true
		if errs := vector.CheckTransport(r); len(errs) > 0 {
			t.Errorf("%s over TLS: %v\n%q", name, errs, s)
		}
	}
}

// TestHTTPSRules: plain-HTTP UI requests get 308 to https, /healthz and
// the APIs do not; HTTPS UI responses carry HSTS when enabled; the session
// cookie is Secure (with the __Host- name) on HTTPS only.
func TestHTTPSRules(t *testing.T) {
	_, plain, secure := tlsTestApp(t)
	client := &http.Client{
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, //nolint:gosec // self-signed test listener
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       10 * time.Second,
	}
	defer client.CloseIdleConnections()
	do := func(method, url, body string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, url, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Tomoshibi-Request", "1")
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return resp
	}
	if r := do("GET", "http://"+plain+"/boards/1?x=2", ""); r.StatusCode != http.StatusPermanentRedirect || r.Header.Get("Location") != "https://127.0.0.1/boards/1?x=2" {
		t.Errorf("plain UI: %d %q", r.StatusCode, r.Header.Get("Location"))
	}
	for _, path := range []string{"/healthz", "/api/t1/me"} {
		if r := do("GET", "http://"+plain+path, ""); r.StatusCode == http.StatusPermanentRedirect || r.Header.Get("Strict-Transport-Security") != "" {
			t.Errorf("plain %s: %d HSTS %q", path, r.StatusCode, r.Header.Get("Strict-Transport-Security"))
		}
	}
	if r := do("GET", "https://"+secure+"/", ""); r.StatusCode == http.StatusPermanentRedirect || r.Header.Get("Strict-Transport-Security") != tlsx.HSTSValue {
		t.Errorf("HTTPS UI: %d HSTS %q", r.StatusCode, r.Header.Get("Strict-Transport-Security"))
	}
	if r := do("GET", "https://"+secure+"/healthz", ""); r.StatusCode != 200 || r.Header.Get("Strict-Transport-Security") != "" {
		t.Errorf("HTTPS /healthz: %d HSTS %q", r.StatusCode, r.Header.Get("Strict-Transport-Security"))
	}
	login := `{"email":"owner70001@example.invalid","password":"correct horse battery"}`
	for _, tt := range []struct {
		url, cookie string
		secure      bool
	}{
		{"http://" + plain, "tomoshibi_session", false},
		{"https://" + secure, "__Host-tomoshibi_session", true},
	} {
		r := do("POST", tt.url+"/api/t1/session", login)
		cookies := r.Cookies()
		if r.StatusCode != 200 || len(cookies) != 1 || cookies[0].Name != tt.cookie || cookies[0].Secure != tt.secure {
			t.Errorf("login at %s: %d %v", tt.url, r.StatusCode, cookies)
		}
	}
}

// TestServeConnTLS: the in-process path takes a TLS connection too
// (compat-tests/runner -tls).
func TestServeConnTLS(t *testing.T) {
	dir := t.TempDir()
	ts, err := tlsx.New(tlsx.Config{Mode: tlsx.ModeSelfSigned, DataDir: dir, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	a := newApp(t, Options{TLS: ts})
	client, server := vector.Pipe()
	a.ServeConn(ts.Conn(server))
	c := tls.Client(client, &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // self-signed test listener
	r := roundTrip(t, c, "GET /api/v2/channels/70001/data?n=1 HTTP/1.0\r\n\r\n")
	_ = c.Close()
	if errs := vector.CheckTransport(r); len(errs) > 0 || r.Status != 404 {
		t.Errorf("%d %v\n%q", r.Status, errs, r.Raw)
	}
}
