// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package tlsx

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"
	"golang.org/x/net/idna"
)

// Mode selects where the certificate of the TLS listener comes from
// (tls.mode).
type Mode string

// Modes.
const (
	// ModeOff: no TLS listener (default).
	ModeOff Mode = "off"
	// ModeACME: certificates from an ACME CA (Let's Encrypt by default),
	// obtained and renewed by golang.org/x/crypto/acme/autocert.
	ModeACME Mode = "acme"
	// ModeFiles: a certificate and key from PEM files, reloaded on SIGHUP.
	ModeFiles Mode = "files"
	// ModeSelfSigned: a self-signed certificate generated once into
	// <data>/tls, for LAN use (browsers warn).
	ModeSelfSigned Mode = "selfsigned"
)

// ParseMode parses tls.mode; "" means off.
func ParseMode(s string) (Mode, error) {
	switch m := Mode(strings.ToLower(strings.TrimSpace(s))); m {
	case "":
		return ModeOff, nil
	case ModeOff, ModeACME, ModeFiles, ModeSelfSigned:
		return m, nil
	}
	return "", fmt.Errorf("unknown TLS mode %q (want off, acme, files or selfsigned)", s)
}

// LetsEncryptURL is the default ACME directory (Let's Encrypt production).
const LetsEncryptURL = acme.LetsEncryptURL

// HSTSValue is the Strict-Transport-Security header sent on HTTPS web UI
// responses when tls.hsts is on.
const HSTSValue = "max-age=31536000"

// Config selects and configures the TLS mode. The zero value is ModeOff.
type Config struct {
	Mode Mode
	// Domains (tls.domains): the names the certificate is for. acme: DNS
	// names (at least one; the first is the default for clients that send
	// no SNI and for server.public_url). selfsigned: names and IP
	// addresses for the subject alternative names (default: localhost,
	// the host name and the loopback addresses).
	Domains []string
	// Email (tls.email) is the ACME account contact; optional.
	Email string
	// CertFile and KeyFile (tls.cert, tls.key) are the PEM files of
	// ModeFiles.
	CertFile, KeyFile string
	// ACMEDirectory is the ACME directory URL; "" means LetsEncryptURL.
	// Another directory (staging, a test CA) gets its own cache directory.
	ACMEDirectory string
	// DataDir is the data directory: ACME state goes to <DataDir>/acme,
	// the self-signed pair to <DataDir>/tls.
	DataDir string
	// RedirectUI (tls.redirect_ui): plain-HTTP requests for the web UI and
	// the native API are answered 308 to https (never /api/v2, the ACME
	// challenge or /healthz).
	RedirectUI bool
	// HSTS (tls.hsts): HTTPS web UI responses carry HSTSValue.
	HSTS bool
	// Log receives certificate events; nil means slog.Default().
	Log *slog.Logger
	// ACMEHTTPClient is the HTTP client that talks to the ACME directory;
	// nil means the default client. Tests use it to trust a test CA.
	ACMEHTTPClient *http.Client
	// Now returns the current time (self-signed validity); nil means
	// time.Now.
	Now func() time.Time
}

// Validate checks the settings of the selected mode.
func (c Config) Validate() error {
	_, err := c.normalized()
	return err
}

// normalized validates c and returns it with lower-case, deduplicated
// domains.
func (c Config) normalized() (Config, error) {
	m, err := ParseMode(string(c.Mode))
	if err != nil {
		return c, err
	}
	c.Mode = m
	var names []string
	seen := map[string]bool{}
	for _, d := range c.Domains {
		d = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(d)), ".")
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		names = append(names, d)
	}
	c.Domains = names
	switch c.Mode {
	case ModeOff:
		return c, nil
	case ModeACME:
		if len(c.Domains) == 0 {
			return c, errors.New("tls mode acme needs at least one domain (--tls-domain, tls.domains)")
		}
		for _, d := range c.Domains {
			if err := checkACMEDomain(d); err != nil {
				return c, err
			}
		}
		if c.Email != "" && !strings.Contains(c.Email, "@") {
			return c, fmt.Errorf("tls email %q is not an e-mail address", c.Email)
		}
		if c.ACMEDirectory != "" {
			u, err := url.Parse(c.ACMEDirectory)
			if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
				return c, fmt.Errorf("ACME directory %q: want an http(s) URL", c.ACMEDirectory)
			}
		}
	case ModeFiles:
		if c.CertFile == "" || c.KeyFile == "" {
			return c, errors.New("tls mode files needs a certificate and a key file (--tls-cert, --tls-key)")
		}
	case ModeSelfSigned:
		for _, d := range c.Domains {
			if net.ParseIP(d) == nil && checkName(d) != nil {
				return c, fmt.Errorf("tls domain %q: not a host name or IP address", d)
			}
		}
	}
	if c.Mode != ModeOff && c.DataDir == "" {
		return c, errors.New("tls: no data directory")
	}
	return c, nil
}

// checkACMEDomain accepts the DNS names an ACME CA can validate with
// HTTP-01 or TLS-ALPN-01: no IP addresses, no wildcards, at least two
// labels.
func checkACMEDomain(d string) error {
	if net.ParseIP(d) != nil {
		return fmt.Errorf("tls domain %q: acme mode needs a DNS name, not an IP address (use selfsigned or files)", d)
	}
	if strings.Contains(d, "*") {
		return fmt.Errorf("tls domain %q: wildcard names need DNS-01, which acme mode does not do", d)
	}
	if err := checkName(d); err != nil {
		return err
	}
	if !strings.Contains(d, ".") {
		return fmt.Errorf("tls domain %q: acme mode needs a fully qualified name", d)
	}
	return nil
}

// checkName accepts a host name (internationalised names in either form).
func checkName(d string) error {
	a, err := idna.Lookup.ToASCII(d)
	if err != nil || a == "" || len(a) > 253 {
		return fmt.Errorf("tls domain %q: not a valid host name", d)
	}
	return nil
}

// DefaultPublicURL is the default of server.public_url for c: https://
// and the first domain in acme mode, "" otherwise.
func DefaultPublicURL(c Config) string {
	n, err := c.normalized()
	if err != nil || n.Mode != ModeACME || len(n.Domains) == 0 {
		return ""
	}
	host, err := idna.Lookup.ToASCII(n.Domains[0])
	if err != nil {
		return ""
	}
	return "https://" + host
}

// Server provides the certificates and the TLS configuration of one mode.
// Its listeners and connections speak HTTP/1.1 only (ALPN http/1.1, plus
// acme-tls/1 for TLS-ALPN-01 in acme mode).
type Server struct {
	cfg Config
	log *slog.Logger
	now func() time.Time

	manager  *autocert.Manager // acme
	acmeHTTP http.Handler      // acme: HTTP-01 responder

	mu   sync.RWMutex
	cert *tls.Certificate // files, selfsigned
}

// New builds the Server of c's mode; it returns nil and no error for
// ModeOff. Files are read (files mode) or generated (selfsigned) here, so
// configuration errors surface at start-up.
func New(c Config) (*Server, error) {
	c, err := c.normalized()
	if err != nil {
		return nil, err
	}
	if c.Mode == ModeOff {
		return nil, nil
	}
	s := &Server{cfg: c, log: c.Log, now: c.Now}
	if s.log == nil {
		s.log = slog.Default()
	}
	if s.now == nil {
		s.now = time.Now
	}
	switch c.Mode {
	case ModeACME:
		if err := s.setupACME(); err != nil {
			return nil, err
		}
	case ModeFiles:
		if err := s.Reload(); err != nil {
			return nil, err
		}
	case ModeSelfSigned:
		cert, err := loadOrCreateSelfSigned(filepath.Join(c.DataDir, SelfSignedDir), s.selfSignedNames(), s.now(), s.log)
		if err != nil {
			return nil, err
		}
		s.cert = cert
	}
	return s, nil
}

// Mode returns the TLS mode.
func (s *Server) Mode() Mode { return s.cfg.Mode }

// Domains returns the configured domains (normalised).
func (s *Server) Domains() []string { return append([]string(nil), s.cfg.Domains...) }

// ACMECacheDir returns the directory of the ACME account key and
// certificates for dir (the ACME directory URL; "" = Let's Encrypt):
// <data>/acme for Let's Encrypt production, a sub-directory named after
// the host of any other directory, so that certificates of a staging or
// test CA are never served once the production CA is configured.
func ACMECacheDir(dataDir, dir string) string {
	base := filepath.Join(dataDir, "acme")
	if dir == "" || dir == LetsEncryptURL {
		return base
	}
	host := dir
	if u, err := url.Parse(dir); err == nil && u.Host != "" {
		host = u.Host
	}
	clean := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' {
			return r
		}
		return '_'
	}, host)
	return filepath.Join(base, "directory-"+clean)
}

func (s *Server) setupACME() error {
	dir := ACMECacheDir(s.cfg.DataDir, s.cfg.ACMEDirectory)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("ACME cache directory: %w", err)
	}
	// MkdirAll keeps the mode of existing directories: the account key and
	// the private keys live here.
	_ = os.Chmod(filepath.Join(s.cfg.DataDir, "acme"), 0o700)
	_ = os.Chmod(dir, 0o700)
	dirURL := s.cfg.ACMEDirectory
	if dirURL == "" {
		dirURL = LetsEncryptURL
	}
	s.manager = &autocert.Manager{
		Prompt:     autocert.AcceptTOS,
		Cache:      autocert.DirCache(dir),
		HostPolicy: autocert.HostWhitelist(s.cfg.Domains...),
		Email:      s.cfg.Email,
		Client:     &acme.Client{DirectoryURL: dirURL, HTTPClient: s.cfg.ACMEHTTPClient, UserAgent: "tomoshibi"},
	}
	// HTTPHandler also enables HTTP-01 next to TLS-ALPN-01. Requests that
	// are not challenges never reach it (Handler routes only the challenge
	// prefix here).
	s.acmeHTTP = s.manager.HTTPHandler(http.NotFoundHandler())
	return nil
}

// cipherSuites are the TLS 1.2 suites offered: ECDHE with AEAD only
// (TLS 1.3 suites are not configurable and all are modern).
var cipherSuites = []uint16{
	tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256,
	tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256,
	tls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384,
	tls.TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384,
	tls.TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305_SHA256,
	tls.TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305_SHA256,
}

// TLSConfig returns the configuration of the TLS listener: TLS 1.2 and
// later, ECDHE-AEAD suites for TLS 1.2, ALPN http/1.1 only (the wire layer
// serves HTTP/1.1; DESIGN 4), plus acme-tls/1 in acme mode.
func (s *Server) TLSConfig() *tls.Config {
	cfg := &tls.Config{
		MinVersion:     tls.VersionTLS12,
		CipherSuites:   append([]uint16(nil), cipherSuites...),
		NextProtos:     []string{"http/1.1"},
		GetCertificate: s.getCertificate,
	}
	if s.cfg.Mode == ModeACME {
		cfg.NextProtos = append(cfg.NextProtos, acme.ALPNProto)
	}
	return cfg
}

func (s *Server) getCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	switch s.cfg.Mode {
	case ModeACME:
		if hello.ServerName == "" {
			// Clients that send no SNI (some small TLS stacks, access by
			// IP address) get the certificate of the first domain.
			h := *hello
			h.ServerName = s.cfg.Domains[0]
			hello = &h
		}
		return s.manager.GetCertificate(hello)
	case ModeSelfSigned:
		return s.selfSignedCertificate()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cert, nil
}

// Listener returns l with TLS on top: accepted connections are server-side
// TLS connections (handshake on the first read) whose CloseWrite ends the
// TLS stream and then half-closes the socket, so that the lingering close
// of internal/wire behaves as on plain connections. Put the wire layer on
// top of this listener, never below it: the request-head repair must see
// plaintext.
func (s *Server) Listener(l net.Listener) net.Listener {
	return &listener{Listener: l, cfg: s.TLSConfig()}
}

// Conn returns the server side of a TLS connection over c (the in-process
// vector path).
func (s *Server) Conn(c net.Conn) net.Conn {
	return &Conn{Conn: tls.Server(c, s.TLSConfig())}
}

type listener struct {
	net.Listener
	cfg *tls.Config
}

func (l *listener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &Conn{Conn: tls.Server(c, l.cfg)}, nil
}

// Conn is a server-side TLS connection (see Listener).
type Conn struct {
	*tls.Conn
	writing atomic.Int32 // Write calls in progress
}

// Write writes application data (tls.Conn.Write).
func (c *Conn) Write(p []byte) (int, error) {
	c.writing.Add(1)
	defer c.writing.Add(-1)
	return c.Conn.Write(p)
}

// CloseWrite sends the TLS close_notify alert and then shuts down the
// writing side of the underlying connection. While a Write is in progress
// (the server closes a connection whose reader stalled) the alert is
// skipped: crypto/tls would wait for that write to finish first. The
// half-close then ends the stalled write at once, as on plain TCP.
func (c *Conn) CloseWrite() error {
	var err error
	if c.writing.Load() == 0 {
		err = c.Conn.CloseWrite()
	}
	if cw, ok := c.NetConn().(interface{ CloseWrite() error }); ok {
		err = errors.Join(err, cw.CloseWrite())
	}
	return err
}

// Reload re-reads the certificate and key files (files mode; SIGHUP). On
// error the certificate in use is kept. In selfsigned mode it renews the
// certificate when it no longer covers the names or is about to expire;
// in acme mode it does nothing (autocert renews by itself).
func (s *Server) Reload() error {
	switch s.cfg.Mode {
	case ModeFiles:
		cert, err := tls.LoadX509KeyPair(s.cfg.CertFile, s.cfg.KeyFile)
		if err != nil {
			return fmt.Errorf("tls certificate files: %w", err)
		}
		if cert.Leaf == nil {
			return errors.New("tls certificate files: no certificate")
		}
		now := s.now()
		if now.After(cert.Leaf.NotAfter) {
			s.log.Warn("the TLS certificate has expired", "file", s.cfg.CertFile, "not_after", cert.Leaf.NotAfter)
		}
		s.mu.Lock()
		s.cert = &cert
		s.mu.Unlock()
		s.log.Info("TLS certificate loaded", "file", s.cfg.CertFile, "names", certNames(cert.Leaf), "not_after", cert.Leaf.NotAfter.UTC())
	case ModeSelfSigned:
		_, err := s.selfSignedCertificate()
		return err
	}
	return nil
}

// Prefetch obtains the certificates of every domain in acme mode, so that
// the first visitor does not wait for the CA and errors appear in the log
// at start-up. Call it once the listeners serve (the CA validates through
// them); it returns when every attempt has finished or ctx ends.
func (s *Server) Prefetch(ctx context.Context) {
	if s.cfg.Mode != ModeACME {
		return
	}
	var wg sync.WaitGroup
	for _, d := range s.cfg.Domains {
		wg.Go(func() {
			// A hello of an ECDSA-capable client, so that autocert
			// obtains the ECDSA certificate browsers use.
			hello := &tls.ClientHelloInfo{ServerName: d,
				SignatureSchemes: []tls.SignatureScheme{tls.ECDSAWithP256AndSHA256},
				SupportedCurves:  []tls.CurveID{tls.CurveP256},
				CipherSuites:     []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256}}
			done := make(chan error, 1)
			go func() {
				_, err := s.manager.GetCertificate(hello)
				done <- err
			}()
			select {
			case err := <-done:
				if err != nil {
					s.log.Warn("ACME certificate not obtained yet; retried at the next HTTPS connection (check DNS and that ports 80 and 443 are reachable)",
						"domain", d, "err", err)
					return
				}
				s.log.Info("ACME certificate ready", "domain", d)
			case <-ctx.Done():
			}
		})
	}
	wg.Wait()
}
