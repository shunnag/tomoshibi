// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package mailer

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"math/big"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
)

// fakeSMTP is a minimal SMTP server on loopback: EHLO, STARTTLS, AUTH
// PLAIN, MAIL, RCPT, DATA, RSET, NOOP, QUIT. It records what it received.
type fakeSMTP struct {
	t        *testing.T
	ln       net.Listener
	tls      *tls.Config // STARTTLS offered when set and not implicit
	implicit bool
	user     string
	pass     string

	mu       sync.Mutex
	authed   []string // user names that authenticated
	from     []string
	rcpt     []string
	data     []string
	sawPlain bool // AUTH attempted on a plain-text connection
}

func newFakeSMTP(t *testing.T, tc *tls.Config, implicit bool) *fakeSMTP {
	t.Helper()
	var ln net.Listener
	var err error
	if implicit {
		ln, err = tls.Listen("tcp", "127.0.0.1:0", tc)
	} else {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSMTP{t: t, ln: ln, tls: tc, implicit: implicit, user: "mailer", pass: "s3cret-pass"}
	t.Cleanup(func() { _ = ln.Close() })
	go f.serve()
	return f
}

func (f *fakeSMTP) port() int { return f.ln.Addr().(*net.TCPAddr).Port }

func (f *fakeSMTP) serve() {
	for {
		c, err := f.ln.Accept()
		if err != nil {
			return
		}
		go f.handle(c)
	}
}

func (f *fakeSMTP) handle(c net.Conn) {
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	encrypted := f.implicit
	r := bufio.NewReader(c)
	w := func(s string) { _, _ = c.Write([]byte(s + "\r\n")) }
	w("220 fake ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		cmd := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
			ext := []string{"250-fake", "250-8BITMIME", "250-SMTPUTF8"}
			if f.tls != nil && !encrypted {
				ext = append(ext, "250-STARTTLS")
			}
			ext = append(ext, "250 AUTH PLAIN LOGIN")
			for _, e := range ext {
				w(e)
			}
		case cmd == "STARTTLS":
			w("220 go ahead")
			tc := tls.Server(c, f.tls)
			if err := tc.Handshake(); err != nil {
				return
			}
			c, r, encrypted = tc, bufio.NewReader(tc), true
		case strings.HasPrefix(cmd, "AUTH PLAIN"):
			f.mu.Lock()
			if !encrypted {
				f.sawPlain = true
			}
			f.mu.Unlock()
			arg := strings.TrimSpace(line[len("AUTH PLAIN"):])
			if arg == "" {
				w("334 ")
				if arg, err = r.ReadString('\n'); err != nil {
					return
				}
				arg = strings.TrimSpace(arg)
			}
			b, _ := base64.StdEncoding.DecodeString(arg)
			parts := strings.Split(string(b), "\x00")
			if len(parts) == 3 && parts[1] == f.user && parts[2] == f.pass {
				f.mu.Lock()
				f.authed = append(f.authed, parts[1])
				f.mu.Unlock()
				w("235 ok")
			} else {
				w("535 bad credentials")
			}
		case strings.HasPrefix(cmd, "AUTH"):
			f.mu.Lock()
			if !encrypted {
				f.sawPlain = true
			}
			f.mu.Unlock()
			w("504 unsupported")
		case strings.HasPrefix(cmd, "MAIL FROM:"):
			f.mu.Lock()
			f.from = append(f.from, line[len("MAIL FROM:"):])
			f.mu.Unlock()
			w("250 ok")
		case strings.HasPrefix(cmd, "RCPT TO:"):
			f.mu.Lock()
			f.rcpt = append(f.rcpt, line[len("RCPT TO:"):])
			f.mu.Unlock()
			w("250 ok")
		case cmd == "DATA":
			w("354 end with .")
			var sb strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				sb.WriteString(l)
			}
			f.mu.Lock()
			f.data = append(f.data, sb.String())
			f.mu.Unlock()
			w("250 queued")
		case cmd == "RSET", cmd == "NOOP":
			w("250 ok")
		case cmd == "QUIT":
			w("221 bye")
			return
		default:
			w("502 unknown")
		}
	}
}

// selfSigned returns a server certificate for 127.0.0.1 and a client
// configuration that trusts it.
func selfSigned(t *testing.T) (server, client *tls.Config) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "127.0.0.1"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12},
		&tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
}

func settings(t *testing.T, kv map[string]any) func() config.Snapshot {
	t.Helper()
	s, err := config.NewSnapshot(kv)
	if err != nil {
		t.Fatal(err)
	}
	return func() config.Snapshot { return s }
}

var msg = Message{To: []string{"user@example.invalid"}, Subject: "パスワードの再設定 / Password reset", Text: "こんにちは\nhello"}

func TestNotConfigured(t *testing.T) {
	m := NewSMTP(settings(t, nil), SMTPOptions{})
	if m.Configured() {
		t.Fatal("configured without smtp.host")
	}
	if err := m.Send(t.Context(), msg); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("Send = %v", err)
	}
	m = NewSMTP(settings(t, map[string]any{config.KeySMTPHost: "127.0.0.1", config.KeySMTPFrom: "not an address"}), SMTPOptions{})
	if m.Configured() {
		t.Fatal("configured with a malformed sender")
	}
}

func TestSendModes(t *testing.T) {
	srvTLS, cliTLS := selfSigned(t)
	opened := ""
	open := func(stored string) (string, error) {
		opened = stored
		return strings.TrimPrefix(stored, "sealed:"), nil
	}
	for _, tc := range []struct {
		name     string
		mode     string
		server   *tls.Config
		implicit bool
		auth     bool
	}{
		{"starttls with auth", "starttls", srvTLS, false, true},
		{"implicit tls with auth", "tls", srvTLS, true, true},
		{"none without auth", "none", nil, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeSMTP(t, tc.server, tc.implicit)
			kv := map[string]any{config.KeySMTPHost: "127.0.0.1", config.KeySMTPPort: int64(f.port()),
				config.KeySMTPFrom: "Tomoshibi <tomoshibi@example.invalid>", config.KeySMTPTLS: tc.mode}
			if tc.auth {
				kv[config.KeySMTPUser], kv[config.KeySMTPPassword] = f.user, "sealed:"+f.pass
			}
			m := NewSMTP(settings(t, kv), SMTPOptions{Open: open, TLSConfig: cliTLS, Timeout: 5 * time.Second})
			if !m.Configured() {
				t.Fatal("not configured")
			}
			if err := m.Send(t.Context(), msg); err != nil {
				t.Fatalf("Send: %v", err)
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.data) != 1 || !strings.Contains(f.from[0], "tomoshibi@example.invalid") || !strings.Contains(f.rcpt[0], "user@example.invalid") {
				t.Fatalf("received from %v rcpt %v data %d", f.from, f.rcpt, len(f.data))
			}
			if !strings.Contains(f.data[0], "Subject:") || !strings.Contains(f.data[0], "=?UTF-8?") || !strings.Contains(f.data[0], "text/plain") ||
				!strings.Contains(f.data[0], "@example.invalid>\r\n") || strings.Contains(f.data[0], ".local>") {
				t.Fatalf("message:\n%s", f.data[0])
			}
			if tc.auth && (len(f.authed) != 1 || opened != "sealed:"+f.pass) {
				t.Fatalf("auth %v opened %q", f.authed, opened)
			}
			if f.sawPlain {
				t.Fatal("authentication was attempted on a plain-text connection")
			}
		})
	}
}

// TestNoPasswordOverPlainText: with smtp.tls = none the password is never
// sent; the delivery fails instead.
func TestNoPasswordOverPlainText(t *testing.T) {
	f := newFakeSMTP(t, nil, false)
	m := NewSMTP(settings(t, map[string]any{config.KeySMTPHost: "127.0.0.1", config.KeySMTPPort: int64(f.port()),
		config.KeySMTPFrom: "tomoshibi@example.invalid", config.KeySMTPTLS: "none",
		config.KeySMTPUser: f.user, config.KeySMTPPassword: f.pass}), SMTPOptions{Timeout: 5 * time.Second})
	err := m.Send(t.Context(), msg)
	if err == nil {
		t.Fatal("sent with a password over a plain-text connection")
	}
	if strings.Contains(err.Error(), f.pass) {
		t.Fatalf("the error shows the password: %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sawPlain || len(f.authed) > 0 {
		t.Fatal("the password went over a plain-text connection")
	}
}

// TestStartTLSRequired: starttls refuses a server that does not offer it.
func TestStartTLSRequired(t *testing.T) {
	f := newFakeSMTP(t, nil, false)
	m := NewSMTP(settings(t, map[string]any{config.KeySMTPHost: "127.0.0.1", config.KeySMTPPort: int64(f.port()),
		config.KeySMTPFrom: "tomoshibi@example.invalid"}), SMTPOptions{Timeout: 5 * time.Second})
	if err := m.Send(t.Context(), msg); err == nil {
		t.Fatal("sent without STARTTLS")
	}
}

func TestSendCancelled(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() { // accepts and never answers
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer func() { _ = c.Close() }()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	m := NewSMTP(settings(t, map[string]any{config.KeySMTPHost: "127.0.0.1", config.KeySMTPPort: int64(port),
		config.KeySMTPFrom: "tomoshibi@example.invalid", config.KeySMTPTLS: "none"}), SMTPOptions{Timeout: 2 * time.Second})
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := m.Send(ctx, msg); err == nil {
		t.Fatal("sent to a silent server")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("Send took %v", d)
	}
}
