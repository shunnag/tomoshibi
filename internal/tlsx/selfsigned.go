// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package tlsx

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/net/idna"
)

// Files of the self-signed mode, in <data>/SelfSignedDir.
const (
	SelfSignedDir      = "tls"
	SelfSignedCertFile = "selfsigned-cert.pem"
	SelfSignedKeyFile  = "selfsigned-key.pem"
)

// SelfSignedValidity is the lifetime of a generated certificate: 825 days,
// the longest that Apple platforms accept for a certificate trusted by the
// user.
const SelfSignedValidity = 825 * 24 * time.Hour

// selfSignedRenewBefore: a certificate that expires within this time is
// replaced at start-up, on SIGHUP or at the next handshake.
const selfSignedRenewBefore = 30 * 24 * time.Hour

// DefaultSelfSignedNames are the names of a self-signed certificate when
// no domain is configured: localhost, the host name and the loopback
// addresses.
func DefaultSelfSignedNames() []string {
	names := []string{"localhost"}
	if h, err := os.Hostname(); err == nil {
		h = strings.TrimSuffix(strings.ToLower(h), ".")
		if h != "" && h != "localhost" && checkName(h) == nil {
			names = append(names, h)
		}
	}
	return append(names, "127.0.0.1", "::1")
}

func (s *Server) selfSignedNames() []string {
	if len(s.cfg.Domains) > 0 {
		return s.cfg.Domains
	}
	return DefaultSelfSignedNames()
}

// selfSignedCertificate returns the certificate in use, replacing it first
// when it is about to expire.
func (s *Server) selfSignedCertificate() (*tls.Certificate, error) {
	now := s.now()
	s.mu.RLock()
	cert := s.cert
	s.mu.RUnlock()
	if cert != nil && fresh(cert.Leaf, now) {
		return cert, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cert != nil && fresh(s.cert.Leaf, now) {
		return s.cert, nil
	}
	next, err := loadOrCreateSelfSigned(filepath.Join(s.cfg.DataDir, SelfSignedDir), s.selfSignedNames(), now, s.log)
	if err != nil {
		if s.cert != nil {
			s.log.Warn("cannot renew the self-signed TLS certificate; keeping the current one", "err", err)
			return s.cert, nil
		}
		return nil, err
	}
	s.cert = next
	return next, nil
}

func fresh(leaf *x509.Certificate, now time.Time) bool {
	return leaf != nil && !now.Before(leaf.NotBefore) && now.Before(leaf.NotAfter.Add(-selfSignedRenewBefore))
}

// loadOrCreateSelfSigned returns the pair in dir when it is valid for a
// while yet and covers names; otherwise it generates a new one and writes
// it there (directory 0700, key 0600).
func loadOrCreateSelfSigned(dir string, names []string, now time.Time, log *slog.Logger) (*tls.Certificate, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("self-signed certificate directory: %w", err)
	}
	_ = os.Chmod(dir, 0o700)
	certPath, keyPath := filepath.Join(dir, SelfSignedCertFile), filepath.Join(dir, SelfSignedKeyFile)
	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	switch {
	case err == nil && cert.Leaf != nil && fresh(cert.Leaf, now) && covers(cert.Leaf, names):
		return &cert, nil
	case err == nil:
		log.Info("replacing the self-signed TLS certificate (names changed or it expires soon)", "file", certPath)
	case !errors.Is(err, fs.ErrNotExist):
		log.Warn("cannot read the self-signed TLS certificate; generating a new one", "file", certPath, "err", err)
	}
	certPEM, keyPEM, err := GenerateSelfSigned(names, now)
	if err != nil {
		return nil, err
	}
	if err := writeFileAtomic(keyPath, keyPEM, 0o600); err != nil {
		return nil, err
	}
	if err := writeFileAtomic(certPath, certPEM, 0o644); err != nil {
		return nil, err
	}
	cert, err = tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	log.Info("self-signed TLS certificate generated; browsers show a warning for it", "file", certPath,
		"names", strings.Join(names, ","), "not_after", cert.Leaf.NotAfter.UTC())
	return &cert, nil
}

// GenerateSelfSigned returns a new self-signed certificate and its key
// (PEM): ECDSA P-256, valid for SelfSignedValidity from now (an hour of
// clock skew allowed), server authentication only, with names as DNS or
// IP subject alternative names.
func GenerateSelfSigned(names []string, now time.Time) (certPEM, keyPEM []byte, err error) {
	if len(names) == 0 {
		return nil, nil, errors.New("self-signed certificate: no names")
	}
	tmpl := &x509.Certificate{
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(SelfSignedValidity),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	for _, n := range names {
		if ip := net.ParseIP(n); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
			continue
		}
		a, err := idna.Lookup.ToASCII(n)
		if err != nil {
			return nil, nil, fmt.Errorf("self-signed certificate: name %q: %w", n, err)
		}
		tmpl.DNSNames = append(tmpl.DNSNames, a)
	}
	cn := names[0]
	if len(cn) > 64 {
		cn = cn[:64]
	}
	tmpl.Subject = pkix.Name{CommonName: cn, Organization: []string{"Tomoshibi (self-signed)"}}
	if tmpl.SerialNumber, err = rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128)); err != nil {
		return nil, nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), nil
}

// covers reports whether leaf names every entry of names.
func covers(leaf *x509.Certificate, names []string) bool {
	for _, n := range names {
		if ip := net.ParseIP(n); ip != nil {
			found := false
			for _, have := range leaf.IPAddresses {
				if have.Equal(ip) {
					found = true
					break
				}
			}
			if !found {
				return false
			}
			continue
		}
		a, err := idna.Lookup.ToASCII(n)
		if err != nil {
			return false
		}
		found := false
		for _, have := range leaf.DNSNames {
			if strings.EqualFold(have, a) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// certNames lists the DNS and IP names of a certificate (for log lines).
func certNames(leaf *x509.Certificate) string {
	names := append([]string(nil), leaf.DNSNames...)
	for _, ip := range leaf.IPAddresses {
		names = append(names, ip.String())
	}
	return strings.Join(names, ",")
}

// writeFileAtomic writes data to path through a temporary file in the same
// directory, so that a crash never leaves a half-written key.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-"+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() { _ = os.Remove(tmp) }()
	if err := f.Chmod(perm); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
