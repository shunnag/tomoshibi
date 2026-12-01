// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

//go:build pebble

// ACME integration test against Pebble, the test CA of Let's Encrypt
// ("make test-acme"; needs Docker and the image PEBBLE_IMAGE). Pebble runs
// in a container and validates against listeners of the real server stack
// on this host (the test domain resolves to the host through
// --add-host <domain>:host-gateway). Containers are removed afterwards.

package tlsx_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/app"
	"github.com/shunnag/tomoshibi/internal/tlsx"
)

const defaultPebbleImage = "ghcr.io/letsencrypt/pebble:2.10.3"

// TestPebble obtains a certificate from Pebble through each challenge
// type, with the other one made impossible, and then serves HTTPS with it.
func TestPebble(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Fatalf("docker is needed for this test: %v", err)
	}
	t.Run("http-01", func(t *testing.T) { testACME(t, "http01.tomoshibi.test", "http-01") })
	t.Run("tls-alpn-01", func(t *testing.T) { testACME(t, "alpn.tomoshibi.test", "tls-alpn-01") })
}

func testACME(t *testing.T, domain, challenge string) {
	host := "127.0.0.1" // Docker Desktop forwards host-gateway to the host's loopback
	if runtime.GOOS == "linux" {
		host = "0.0.0.0" // Docker Engine reaches the host through the bridge address
	}
	plainRaw, err := net.Listen("tcp", host+":0")
	if err != nil {
		t.Fatal(err)
	}
	tlsRaw, err := net.Listen("tcp", host+":0")
	if err != nil {
		t.Fatal(err)
	}
	// The challenge type under test gets the real listener; the other one
	// a closed port, so that autocert cannot succeed with it.
	closed := freePort(t, host)
	httpPort, tlsPort := portOf(plainRaw), closed
	if challenge == "tls-alpn-01" {
		httpPort, tlsPort = closed, portOf(tlsRaw)
	}
	plain := &sniffListener{Listener: plainRaw, marker: []byte("GET " + tlsx.ChallengePrefix)}
	secure := &sniffListener{Listener: tlsRaw, marker: []byte("acme-tls/1")} // ALPN of TLS-ALPN-01 in the ClientHello
	p := startPebble(t, domain, httpPort, tlsPort)

	dataDir := t.TempDir()
	logger := slog.New(slog.NewTextHandler(t.Output(), nil))
	cfg := tlsx.Config{Mode: tlsx.ModeACME, Domains: []string{domain}, Email: "ops@example.com", ACMEDirectory: p.directory,
		DataDir: dataDir, RedirectUI: true, Log: logger, ACMEHTTPClient: p.client}
	srv, err := tlsx.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	a, err := app.New(t.Context(), app.Options{DataDir: dataDir, Logger: logger, TLS: srv, PublicURL: tlsx.DefaultPublicURL(cfg)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	go func() { _ = a.Serve(plain) }()
	go func() { _ = a.Serve(srv.Listener(secure)) }()

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	srv.Prefetch(ctx)

	// HTTPS with the issued certificate, verified against Pebble's root.
	roots := p.issuerRoots(t)
	tlsAddr := net.JoinHostPort("127.0.0.1", strconv.Itoa(portOf(tlsRaw)))
	client := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: roots, NextProtos: []string{"h2", "http/1.1"}},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, tlsAddr)
		},
	}}
	defer client.CloseIdleConnections()
	resp, err := client.Get("https://" + domain + "/healthz")
	if err != nil {
		t.Fatalf("HTTPS with the issued certificate: %v\npebble log:\n%s", err, p.logs(t))
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "ok\n" {
		t.Fatalf("HTTPS /healthz: %d %q", resp.StatusCode, body)
	}
	leaf := resp.TLS.PeerCertificates[0]
	if !slices.Equal(leaf.DNSNames, []string{domain}) || resp.TLS.NegotiatedProtocol != "http/1.1" {
		t.Errorf("certificate names %v, ALPN %q", leaf.DNSNames, resp.TLS.NegotiatedProtocol)
	}
	t.Logf("served certificate: %v issued by %q, valid until %s", leaf.DNSNames, leaf.Issuer.CommonName, leaf.NotAfter.UTC())

	// The challenge type under test validated the domain: Pebble reached
	// only the listener of that type.
	httpSeen, alpnSeen := plain.seen.Load(), secure.seen.Load()
	t.Logf("validation connections: HTTP-01 %d on the plain listener, TLS-ALPN-01 %d on the TLS listener", httpSeen, alpnSeen)
	if (challenge == "http-01") != (httpSeen > 0) || (challenge == "tls-alpn-01") != (alpnSeen > 0) {
		t.Errorf("challenge %s: %d HTTP-01 requests, %d TLS-ALPN-01 handshakes\n%s", challenge, httpSeen, alpnSeen, p.logs(t))
	}
	if _, err := os.Stat(filepath.Join(tlsx.ACMECacheDir(dataDir, p.directory), domain)); err != nil {
		t.Errorf("certificate not cached: %v", err)
	}

	// Plain HTTP: the UI redirects to the public URL (https://<domain>),
	// the device API does not.
	plainAddr := net.JoinHostPort("127.0.0.1", strconv.Itoa(portOf(plainRaw)))
	noFollow := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := noFollow.Get("http://" + plainAddr + "/login")
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Body.Close()
	if r.StatusCode != http.StatusPermanentRedirect || r.Header.Get("Location") != "https://"+domain+"/login" {
		t.Errorf("plain UI: %d %q", r.StatusCode, r.Header.Get("Location"))
	}
	r, err = noFollow.Get("http://" + plainAddr + "/api/v2/channels/70001/data?n=1")
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Body.Close()
	if r.StatusCode != http.StatusNotFound || r.Header.Get("Location") != "" {
		t.Errorf("plain /api/v2: %d %q", r.StatusCode, r.Header.Get("Location"))
	}
}

// pebble is one running Pebble container.
type pebble struct {
	name      string
	directory string       // ACME directory URL
	mgmt      string       // https://localhost:<port> of the management API
	client    *http.Client // trusts Pebble's API certificate
}

func startPebble(t *testing.T, domain string, httpPort, tlsPort int) *pebble {
	t.Helper()
	image := os.Getenv("PEBBLE_IMAGE")
	if image == "" {
		image = defaultPebbleImage
	}
	p := &pebble{name: fmt.Sprintf("tomoshibi-pebble-%d-%d", os.Getpid(), time.Now().UnixNano())}
	docker(t, "create", "--name", p.name, "--add-host", domain+":host-gateway",
		"-p", "127.0.0.1::14000", "-p", "127.0.0.1::15000",
		"-e", "PEBBLE_VA_NOSLEEP=1", "-e", "PEBBLE_WFE_NONCEREJECT=0", "-e", "PEBBLE_AUTHZREUSE=0",
		image, "-config", "/test/config/tomoshibi.json")
	t.Cleanup(func() {
		if out, err := exec.Command("docker", "rm", "-f", p.name).CombinedOutput(); err != nil {
			t.Errorf("docker rm -f %s: %v %s", p.name, err, out)
		}
	})
	dir := t.TempDir()
	cfg := filepath.Join(dir, "tomoshibi.json")
	if err := os.WriteFile(cfg, []byte(fmt.Sprintf(pebbleConfig, httpPort, tlsPort)), 0o644); err != nil {
		t.Fatal(err)
	}
	docker(t, "cp", cfg, p.name+":/test/config/tomoshibi.json")
	docker(t, "cp", p.name+":/test/certs/pebble.minica.pem", filepath.Join(dir, "minica.pem"))
	docker(t, "start", p.name)
	ca, err := os.ReadFile(filepath.Join(dir, "minica.pem"))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		t.Fatal("Pebble's minica certificate does not parse")
	}
	p.client = &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	port := func(inner string) string {
		out := docker(t, "port", p.name, inner)
		_, port, err := net.SplitHostPort(strings.TrimSpace(strings.Split(out, "\n")[0]))
		if err != nil {
			t.Fatalf("docker port %s: %q", inner, out)
		}
		return port
	}
	p.directory = "https://localhost:" + port("14000/tcp") + "/dir"
	p.mgmt = "https://localhost:" + port("15000/tcp")
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		resp, err := p.client.Get(p.directory)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == 200 {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("Pebble did not start: %v\n%s", err, p.logs(t))
		}
	}
	return p
}

// issuerRoots returns the root certificates Pebble issues under.
func (p *pebble) issuerRoots(t *testing.T) *x509.CertPool {
	t.Helper()
	resp, err := p.client.Get(p.mgmt + "/roots/0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(b) {
		t.Fatalf("Pebble root does not parse: %q", b)
	}
	return pool
}

func (p *pebble) logs(t *testing.T) string {
	out, err := exec.Command("docker", "logs", p.name).CombinedOutput()
	if err != nil {
		t.Logf("docker logs: %v", err)
	}
	return string(out)
}

func docker(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// pebbleConfig is Pebble's default configuration with the validation
// ports of this test (httpPort, tlsPort).
const pebbleConfig = `{
  "pebble": {
    "listenAddress": "0.0.0.0:14000",
    "managementListenAddress": "0.0.0.0:15000",
    "certificate": "test/certs/localhost/cert.pem",
    "privateKey": "test/certs/localhost/key.pem",
    "httpPort": %d,
    "tlsPort": %d,
    "ocspResponderURL": "",
    "externalAccountBindingRequired": false,
    "retryAfter": {"authz": 3, "order": 5},
    "keyAlgorithm": "ecdsa",
    "profiles": {"default": {"description": "default", "validityPeriod": 7776000}}
  }
}`

func portOf(l net.Listener) int { return l.Addr().(*net.TCPAddr).Port }

func freePort(t *testing.T, host string) int {
	t.Helper()
	l, err := net.Listen("tcp", host+":0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return portOf(l)
}

// sniffListener counts connections whose first bytes contain marker: an
// HTTP-01 challenge request, or the ALPN protocol of TLS-ALPN-01 in a
// ClientHello.
type sniffListener struct {
	net.Listener
	marker []byte
	seen   atomic.Int32
}

func (l *sniffListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &sniffConn{Conn: c, l: l}, nil
}

type sniffConn struct {
	net.Conn
	l    *sniffListener
	seen bool
}

func (c *sniffConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if !c.seen && n > 0 {
		c.seen = true
		if bytes.Contains(p[:n], c.l.marker) {
			c.l.seen.Add(1)
		}
	}
	return n, err
}

// CloseWrite keeps the lingering close of the wire layer.
func (c *sniffConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}
