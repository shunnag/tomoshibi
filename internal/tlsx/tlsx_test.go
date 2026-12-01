// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package tlsx

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestParseMode(t *testing.T) {
	for in, want := range map[string]Mode{"": ModeOff, "off": ModeOff, "ACME": ModeACME, " files ": ModeFiles, "selfsigned": ModeSelfSigned} {
		if got, err := ParseMode(in); err != nil || got != want {
			t.Errorf("ParseMode(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"on", "self-signed", "letsencrypt"} {
		if _, err := ParseMode(in); err == nil {
			t.Errorf("ParseMode(%q): no error", in)
		}
	}
}

// TestModeSelection: what each mode requires (tls.mode and its keys).
func TestModeSelection(t *testing.T) {
	dir := t.TempDir()
	for _, tt := range []struct {
		name string
		cfg  Config
		ok   bool
	}{
		{"zero value is off", Config{}, true},
		{"off ignores the other keys", Config{Mode: ModeOff, Domains: []string{"*"}}, true},
		{"acme with a domain", Config{Mode: ModeACME, Domains: []string{"tomoshibi.example.org"}, Email: "ops@example.org", DataDir: dir}, true},
		{"acme without e-mail", Config{Mode: ModeACME, Domains: []string{"tomoshibi.example.org"}, DataDir: dir}, true},
		{"acme without domain", Config{Mode: ModeACME, DataDir: dir}, false},
		{"acme with only empty domains", Config{Mode: ModeACME, Domains: []string{"", " "}, DataDir: dir}, false},
		{"acme with an IP address", Config{Mode: ModeACME, Domains: []string{"192.0.2.1"}, DataDir: dir}, false},
		{"acme with a wildcard", Config{Mode: ModeACME, Domains: []string{"*.example.org"}, DataDir: dir}, false},
		{"acme with a single label", Config{Mode: ModeACME, Domains: []string{"tomoshibi"}, DataDir: dir}, false},
		{"acme with a bad e-mail", Config{Mode: ModeACME, Domains: []string{"a.example.org"}, Email: "nobody", DataDir: dir}, false},
		{"acme with a bad directory", Config{Mode: ModeACME, Domains: []string{"a.example.org"}, ACMEDirectory: "ftp://x", DataDir: dir}, false},
		{"acme without data directory", Config{Mode: ModeACME, Domains: []string{"a.example.org"}}, false},
		{"files with both files", Config{Mode: ModeFiles, CertFile: "c.pem", KeyFile: "k.pem", DataDir: dir}, true},
		{"files without key", Config{Mode: ModeFiles, CertFile: "c.pem", DataDir: dir}, false},
		{"files without certificate", Config{Mode: ModeFiles, KeyFile: "k.pem", DataDir: dir}, false},
		{"selfsigned without names", Config{Mode: ModeSelfSigned, DataDir: dir}, true},
		{"selfsigned with names and addresses", Config{Mode: ModeSelfSigned, Domains: []string{"tomoshibi.lan", "192.168.1.10", "fe80::1"}, DataDir: dir}, true},
		{"selfsigned with a bad name", Config{Mode: ModeSelfSigned, Domains: []string{"a b"}, DataDir: dir}, false},
		{"unknown mode", Config{Mode: "on", DataDir: dir}, false},
	} {
		if err := tt.cfg.Validate(); (err == nil) != tt.ok {
			t.Errorf("%s: Validate() = %v, want ok=%v", tt.name, err, tt.ok)
		}
	}
	if s, err := New(Config{}); s != nil || err != nil {
		t.Errorf("New(off) = %v, %v; want nil, nil", s, err)
	}
}

func TestDefaultPublicURL(t *testing.T) {
	acme := Config{Mode: ModeACME, Domains: []string{"Tomoshibi.Example.org.", "b.example.org"}, DataDir: "x"}
	if got := DefaultPublicURL(acme); got != "https://tomoshibi.example.org" {
		t.Errorf("acme: %q", got)
	}
	for _, c := range []Config{{}, {Mode: ModeSelfSigned, Domains: []string{"a.example.org"}, DataDir: "x"}, {Mode: ModeACME, DataDir: "x"}} {
		if got := DefaultPublicURL(c); got != "" {
			t.Errorf("%v: %q, want empty", c.Mode, got)
		}
	}
}

// TestACMESetup: acme mode builds without contacting the CA; the cache
// directory is private and per directory URL; ALPN offers http/1.1 and
// acme-tls/1 only.
func TestACMESetup(t *testing.T) {
	dir := t.TempDir()
	s, err := New(Config{Mode: ModeACME, Domains: []string{"tomoshibi.example.org"}, DataDir: dir, Log: quiet})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(filepath.Join(dir, "acme"))
		if err != nil || fi.Mode().Perm() != 0o700 {
			t.Fatalf("acme cache directory: %v %v", fi, err)
		}
	}
	if got := s.TLSConfig().NextProtos; !slices.Equal(got, []string{"http/1.1", "acme-tls/1"}) {
		t.Errorf("NextProtos %v", got)
	}
	if got := ACMECacheDir(dir, ""); got != filepath.Join(dir, "acme") {
		t.Errorf("default cache: %s", got)
	}
	if got := ACMECacheDir(dir, LetsEncryptURL); got != filepath.Join(dir, "acme") {
		t.Errorf("production cache: %s", got)
	}
	staging := ACMECacheDir(dir, "https://acme-staging-v02.api.letsencrypt.org/directory")
	if staging != filepath.Join(dir, "acme", "directory-acme-staging-v02.api.letsencrypt.org") {
		t.Errorf("staging cache: %s", staging)
	}
	if got := ACMECacheDir(dir, "https://localhost:14000/dir"); got != filepath.Join(dir, "acme", "directory-localhost_14000") {
		t.Errorf("test CA cache: %s", got)
	}
}

// TestRedirectRules: plain-HTTP requests for the web UI get 308 to https;
// /api/v2 (also behind extra slashes), the native API, ACME challenges and
// /healthz never do; HTTPS requests pass, with HSTS on UI paths only when
// enabled.
func TestRedirectRules(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	})
	on := &Server{cfg: Config{Mode: ModeSelfSigned, RedirectUI: true, HSTS: true}}
	off := &Server{cfg: Config{Mode: ModeSelfSigned}}
	for _, tt := range []struct {
		name     string
		s        *Server
		public   string
		method   string
		target   string
		host     string
		tls      bool
		status   int
		location string
		hsts     bool
	}{
		{"device ingest", on, "", "POST", "/api/v2/channels/70001/data", "a.example.org", false, 418, "", false},
		{"device read", on, "", "GET", "/api/v2/channels/70001/data?readKey=k&n=1", "a.example.org", false, 418, "", false},
		{"device read behind extra slashes", on, "", "GET", "//api/v2/channels/70001/data", "a.example.org", false, 418, "", false},
		{"bare /api/v2", on, "", "GET", "/api/v2", "", false, 418, "", false},
		{"native API is redirected", on, "", "POST", "/api/t1/session", "a.example.org", false, 308, "https://a.example.org/api/t1/session", false},
		{"ACME challenge", on, "", "GET", "/.well-known/acme-challenge/token", "a.example.org", false, 418, "", false},
		{"health check", on, "", "GET", "/healthz", "127.0.0.1:8080", false, 418, "", false},
		{"UI root", on, "", "GET", "/", "a.example.org", false, 308, "https://a.example.org/", false},
		{"UI page with query", on, "", "GET", "/boards/3?range=day", "a.example.org", false, 308, "https://a.example.org/boards/3?range=day", false},
		{"UI POST keeps its method (308)", on, "", "POST", "/setup", "a.example.org", false, 308, "https://a.example.org/setup", false},
		{"host port dropped", on, "", "GET", "/login", "192.168.1.10:8080", false, 308, "https://192.168.1.10/login", false},
		{"IPv6 host", on, "", "GET", "/", "[fe80::1]:80", false, 308, "https://[fe80::1]/", false},
		{"public URL wins", on, "https://tomoshibi.example.org", "GET", "/x", "192.0.2.5", false, 308, "https://tomoshibi.example.org/x", false},
		{"http public URL ignored", on, "http://tomoshibi.example.org", "GET", "/x", "192.0.2.5", false, 308, "https://192.0.2.5/x", false},
		{"no host, no redirect", on, "", "GET", "/", "", false, 418, "", false},
		{"redirect off", off, "", "GET", "/", "a.example.org", false, 418, "", false},
		{"HTTPS UI with HSTS", on, "", "GET", "/", "a.example.org", true, 418, "", true},
		{"HTTPS device API without HSTS", on, "", "GET", "/api/v2/channels/1/data", "a.example.org", true, 418, "", false},
		{"HTTPS health check without HSTS", on, "", "GET", "/healthz", "a.example.org", true, 418, "", false},
		{"HTTPS UI, HSTS off", off, "", "GET", "/", "a.example.org", true, 418, "", false},
	} {
		req := httptest.NewRequest(tt.method, "http://placeholder"+tt.target, nil)
		req.Host = tt.host
		if tt.tls {
			req.TLS = &tls.ConnectionState{}
		}
		rec := httptest.NewRecorder()
		tt.s.Handler(next, tt.public).ServeHTTP(rec, req)
		if rec.Code != tt.status || rec.Header().Get("Location") != tt.location {
			t.Errorf("%s: %d %q, want %d %q", tt.name, rec.Code, rec.Header().Get("Location"), tt.status, tt.location)
		}
		if got := rec.Header().Get("Strict-Transport-Security") != ""; got != tt.hsts {
			t.Errorf("%s: HSTS %v, want %v", tt.name, got, tt.hsts)
		}
	}
}

func TestExempt(t *testing.T) {
	for path, want := range map[string]bool{
		"/api/v2/channels/1/data": true, "//api/v2/channels/1/data": true, "/api/v2": true,
		"/.well-known/acme-challenge/x": true, "/healthz": true,
		"/api": false, "/api/t1/me": false, "//api/t1/session": false, "/api/v2x": false,
		"/": false, "/apis": false, "/boards/1": false, "/.well-known/security.txt": false, "/healthz/x": false, "/setup": false,
	} {
		if Exempt(path) != want {
			t.Errorf("Exempt(%q) = %v", path, !want)
		}
	}
}

// TestSelfSigned: the pair is generated once into <data>/tls (directory
// 0700, key 0600), ECDSA P-256 with the configured names, reused at the
// next start, replaced when the names change or expiry nears, and served
// over TLS 1.2+ with ALPN http/1.1.
func TestSelfSigned(t *testing.T) {
	dir := t.TempDir()
	names := []string{"tomoshibi.lan", "192.168.1.10", "::1"}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	cfg := Config{Mode: ModeSelfSigned, Domains: names, DataDir: dir, Log: quiet, Now: func() time.Time { return now }}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	leaf := s.cert.Leaf
	if !slices.Equal(leaf.DNSNames, []string{"tomoshibi.lan"}) || len(leaf.IPAddresses) != 2 ||
		!leaf.IPAddresses[0].Equal(net.ParseIP("192.168.1.10")) || !leaf.IPAddresses[1].Equal(net.IPv6loopback) {
		t.Errorf("names: %v %v", leaf.DNSNames, leaf.IPAddresses)
	}
	if k, ok := leaf.PublicKey.(*ecdsa.PublicKey); !ok || k.Curve != elliptic.P256() {
		t.Errorf("key: %T", leaf.PublicKey)
	}
	if !slices.Equal(leaf.ExtKeyUsage, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}) || leaf.IsCA {
		t.Errorf("usage: %v CA %v", leaf.ExtKeyUsage, leaf.IsCA)
	}
	if got := leaf.NotAfter.Sub(now); got != SelfSignedValidity {
		t.Errorf("validity %v", got)
	}
	if runtime.GOOS != "windows" {
		for path, mode := range map[string]fs.FileMode{
			filepath.Join(dir, SelfSignedDir):                    0o700 | fs.ModeDir,
			filepath.Join(dir, SelfSignedDir, SelfSignedKeyFile): 0o600,
		} {
			if fi, err := os.Stat(path); err != nil || fi.Mode() != mode {
				t.Errorf("%s: %v %v, want %v", path, fi.Mode(), err, mode)
			}
		}
	}

	// The next start reuses the pair; a subset of the names too.
	s2, err := New(Config{Mode: ModeSelfSigned, Domains: []string{"TOMOSHIBI.lan"}, DataDir: dir, Log: quiet, Now: cfg.Now})
	if err != nil || s2.cert.Leaf.SerialNumber.Cmp(leaf.SerialNumber) != 0 {
		t.Fatalf("not reused: %v", err)
	}
	// A new name replaces it.
	s3, err := New(Config{Mode: ModeSelfSigned, Domains: []string{"other.lan"}, DataDir: dir, Log: quiet, Now: cfg.Now})
	if err != nil || s3.cert.Leaf.SerialNumber.Cmp(leaf.SerialNumber) == 0 || !slices.Equal(s3.cert.Leaf.DNSNames, []string{"other.lan"}) {
		t.Fatalf("not replaced for new names: %v", err)
	}
	// Near expiry the next handshake gets a new one.
	serial := s3.cert.Leaf.SerialNumber
	now = now.Add(SelfSignedValidity - 10*24*time.Hour)
	c, err := s3.getCertificate(&tls.ClientHelloInfo{})
	if err != nil || c.Leaf.SerialNumber.Cmp(serial) == 0 || !c.Leaf.NotAfter.After(now.Add(SelfSignedValidity-time.Hour)) {
		t.Fatalf("not renewed near expiry: %v", err)
	}

	// Defaults when no name is configured.
	s4, err := New(Config{Mode: ModeSelfSigned, DataDir: t.TempDir(), Log: quiet})
	if err != nil || !slices.Contains(s4.cert.Leaf.DNSNames, "localhost") || len(s4.cert.Leaf.IPAddresses) != 2 {
		t.Fatalf("default names: %v %v", s4.cert.Leaf.DNSNames, err)
	}
}

// TestHandshake serves through Listener: TLS 1.2 and 1.3 work with the
// certificate trusted, ALPN settles on http/1.1 even when h2 is offered,
// TLS 1.1 is refused, and CloseWrite reaches the client as EOF.
func TestHandshake(t *testing.T) {
	s, err := New(Config{Mode: ModeSelfSigned, Domains: []string{"localhost", "127.0.0.1"}, DataDir: t.TempDir(), Log: quiet})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("loopback sockets unavailable: %v", err)
	}
	ln := s.Listener(raw)
	defer func() { _ = ln.Close() }()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				_ = c.SetDeadline(time.Now().Add(5 * time.Second))
				buf := make([]byte, 5)
				if _, err := io.ReadFull(c, buf); err != nil {
					return
				}
				_, _ = c.Write(append([]byte("echo:"), buf...))
				_ = c.(interface{ CloseWrite() error }).CloseWrite()
				_, _ = io.Copy(io.Discard, c)
			}()
		}
	}()
	pool := x509.NewCertPool()
	pool.AddCert(s.cert.Leaf)
	for _, v := range []uint16{tls.VersionTLS12, tls.VersionTLS13} {
		c, err := tls.Dial("tcp", raw.Addr().String(), &tls.Config{RootCAs: pool, ServerName: "localhost",
			MinVersion: v, MaxVersion: v, NextProtos: []string{"h2", "http/1.1"}})
		if err != nil {
			t.Fatalf("TLS %x: %v", v, err)
		}
		if p := c.ConnectionState().NegotiatedProtocol; p != "http/1.1" {
			t.Errorf("TLS %x: ALPN %q", v, p)
		}
		_, _ = c.Write([]byte("hello"))
		got, err := io.ReadAll(c)
		_ = c.Close()
		if err != nil || !bytes.Equal(got, []byte("echo:hello")) {
			t.Errorf("TLS %x: %q %v (want the reply, then EOF)", v, got, err)
		}
	}
	if c, err := tls.Dial("tcp", raw.Addr().String(), &tls.Config{InsecureSkipVerify: true, MaxVersion: tls.VersionTLS11}); err == nil { //nolint:gosec // checks that TLS 1.1 is refused
		_ = c.Close()
		t.Error("TLS 1.1 accepted")
	}
	if cfg := s.TLSConfig(); cfg.MinVersion != tls.VersionTLS12 || !slices.Equal(cfg.CipherSuites, cipherSuites) {
		t.Errorf("MinVersion %x, suites %v", cfg.MinVersion, cfg.CipherSuites)
	}
}

// TestCloseWriteDuringStalledWrite: closing a connection whose client
// stopped reading does not wait for the stalled write (crypto/tls would
// hold close_notify until the write deadline).
func TestCloseWriteDuringStalledWrite(t *testing.T) {
	s, err := New(Config{Mode: ModeSelfSigned, DataDir: t.TempDir(), Log: quiet})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("loopback sockets unavailable: %v", err)
	}
	ln := s.Listener(raw)
	defer func() { _ = ln.Close() }()
	dialed := make(chan *tls.Conn, 1)
	go func() {
		client, err := tls.Dial("tcp", raw.Addr().String(), &tls.Config{InsecureSkipVerify: true}) //nolint:gosec // self-signed test listener
		if err != nil {
			t.Error(err)
		}
		dialed <- client // never read from: the client stalls
	}()
	c, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(20 * time.Second))
	if err := c.(*Conn).Handshake(); err != nil {
		t.Fatal(err)
	}
	if client := <-dialed; client != nil {
		defer func() { _ = client.Close() }()
	}
	_ = c.SetWriteDeadline(time.Now().Add(20 * time.Second))
	wrote := make(chan error, 1)
	go func() {
		_, err := c.Write(make([]byte, 64<<20)) // far more than the socket buffers hold
		wrote <- err
	}()
	time.Sleep(300 * time.Millisecond)
	start := time.Now()
	_ = c.(*Conn).CloseWrite()
	select {
	case err := <-wrote:
		if err == nil {
			t.Error("the stalled write succeeded")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stalled write not ended by CloseWrite")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("CloseWrite took %v", d)
	}
}

// TestFilesReload: files mode serves the pair from the files and re-reads
// it on Reload (SIGHUP); a broken pair keeps the previous certificate.
func TestFilesReload(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	put := func(name string) {
		c, k, err := GenerateSelfSigned([]string{name}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(certPath, c, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(keyPath, k, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := New(Config{Mode: ModeFiles, CertFile: certPath, KeyFile: keyPath, DataDir: dir, Log: quiet}); err == nil {
		t.Fatal("missing files accepted")
	}
	put("first.example.org")
	s, err := New(Config{Mode: ModeFiles, CertFile: certPath, KeyFile: keyPath, DataDir: dir, Log: quiet})
	if err != nil {
		t.Fatal(err)
	}
	served := func() string {
		c, err := s.getCertificate(&tls.ClientHelloInfo{ServerName: "x"})
		if err != nil {
			t.Fatal(err)
		}
		return c.Leaf.DNSNames[0]
	}
	if got := served(); got != "first.example.org" {
		t.Fatalf("served %s", got)
	}
	put("second.example.org")
	if err := s.Reload(); err != nil || served() != "second.example.org" {
		t.Fatalf("after reload: %s %v", served(), err)
	}
	if err := os.WriteFile(keyPath, []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Reload(); err == nil || served() != "second.example.org" {
		t.Fatalf("broken pair: %v, serving %s", err, served())
	}
}

func TestWriteFileAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	if err := writeFileAtomic(path, []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(path, []byte("b"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "b" {
		t.Fatalf("%q %v", b, err)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("temporary files left: %v", entries)
	}
	if err := writeFileAtomic(filepath.Join(path, "x"), nil, 0o600); err == nil || errors.Is(err, fs.ErrExist) {
		t.Errorf("write below a file: %v", err)
	}
}
