// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/shunnag/tomoshibi/internal/app"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/tlsx"
)

// fallbackTLSListen replaces the default HTTPS address when it cannot be
// bound (port 443 needs privileges on many systems), as :8080 does for 80.
const fallbackTLSListen = ":8443"

// tlsFlags are the serve flags of the HTTPS listener: http.tls_listen and
// the [tls] section (docs/dev/settings.md).
type tlsFlags struct {
	mode, email, cert, key, listen, acmeDirectory *string
	redirectUI, hsts                              *bool
	domains                                       domainFlag
	listenSet                                     bool
}

// domainFlag collects repeated --tls-domain flags; empty values are
// ignored, so that an unset variable in a Compose file ends in the clear
// "needs at least one domain" error instead of a flag syntax error.
type domainFlag []string

func (d *domainFlag) String() string { return strings.Join(*d, ",") }

func (d *domainFlag) Set(s string) error {
	if s = strings.TrimSpace(s); s != "" {
		*d = append(*d, s)
	}
	return nil
}

func addTLSFlags(fs *flag.FlagSet, def config.Bootstrap) *tlsFlags {
	f := &tlsFlags{domains: append(domainFlag(nil), def.TLS.Domains...)}
	f.mode = fs.String("tls-mode", def.TLS.Mode,
		"HTTPS listener: off, acme (Let's Encrypt), files (--tls-cert and --tls-key, re-read on SIGHUP) or selfsigned (LAN; browsers warn)")
	fs.Var(&f.domains, "tls-domain",
		"domain of the certificate; repeat for several (acme: DNS names, the first is the main one; selfsigned: names or IP addresses)")
	f.email = fs.String("tls-email", def.TLS.Email, "contact e-mail address of the ACME account (optional)")
	f.cert = fs.String("tls-cert", def.TLS.Cert, "PEM certificate chain file (--tls-mode files)")
	f.key = fs.String("tls-key", def.TLS.Key, "PEM private key file (--tls-mode files)")
	f.listen = fs.String("tls-listen", def.HTTP.TLSListen,
		"HTTPS listen address while --tls-mode is not off (the default falls back to "+fallbackTLSListen+" when it cannot be bound)")
	f.acmeDirectory = fs.String("acme-directory", def.TLS.ACMEDirectory,
		"ACME directory URL (default: Let's Encrypt production; e.g. its staging directory for trials)")
	f.redirectUI = fs.Bool("tls-redirect-ui", def.TLS.RedirectUI,
		"answer plain-HTTP web UI requests with a 308 redirect to https; /api/, ACME challenges and /healthz never are")
	f.hsts = fs.Bool("tls-hsts", def.TLS.HSTS,
		"send HSTS on HTTPS web UI responses (browsers then refuse plain HTTP to this host, also for browser-based senders)")
	return f
}

// config returns the tlsx configuration of the parsed flags; call it after
// fs.Parse.
func (f *tlsFlags) config(fs *flag.FlagSet, dataDir string, logger *slog.Logger) (tlsx.Config, error) {
	fs.Visit(func(fl *flag.Flag) {
		if fl.Name == "tls-listen" {
			f.listenSet = true
		}
	})
	mode, err := tlsx.ParseMode(*f.mode)
	if err != nil {
		return tlsx.Config{}, fmt.Errorf("--tls-mode: %w", err)
	}
	c := tlsx.Config{Mode: mode, Domains: f.domains, Email: *f.email, CertFile: *f.cert, KeyFile: *f.key,
		ACMEDirectory: *f.acmeDirectory, DataDir: dataDir, RedirectUI: *f.redirectUI, HSTS: *f.hsts, Log: logger}
	if err := c.Validate(); err != nil {
		return c, err
	}
	if mode == tlsx.ModeOff && (len(f.domains) > 0 || *f.cert != "" || *f.key != "" || f.listenSet) {
		logger.Warn("TLS options are ignored while --tls-mode is off (tls.mode)")
	}
	return c, nil
}

// openTLSListener binds the HTTPS address. The default address falls back
// to fallbackTLSListen with a warning; an explicit one that cannot be
// bound is an error.
func (f *tlsFlags) openTLSListener(stderr io.Writer) (net.Listener, error) {
	ln, err := net.Listen("tcp", *f.listen)
	if err == nil || f.listenSet {
		return ln, err
	}
	fmt.Fprintf(stderr, "\n*** ポート %s を使えません (%v)。HTTPS は代わりに %s で待ち受けます。\n", *f.listen, err, fallbackTLSListen)
	fmt.Fprintf(stderr, "*** 画面の https への転送先はポート 443 のままです。--public-url https://<ホスト名>%s を指定するか、--tls-redirect-ui=false にしてください。\n", fallbackTLSListen)
	fmt.Fprintf(stderr, "*** Cannot listen on %s (%v); HTTPS uses %s instead.\n", *f.listen, err, fallbackTLSListen)
	fmt.Fprintf(stderr, "*** Web UI redirects still go to port 443: set --public-url https://<host>%s or --tls-redirect-ui=false.\n\n", fallbackTLSListen)
	return net.Listen("tcp", fallbackTLSListen)
}

// serveHTTPS serves the TLS listener ln of t on a, reloads the certificate
// files on SIGHUP (files mode) and obtains the ACME certificates in the
// background (acme mode). Serve's result goes to errc.
func serveHTTPS(ctx context.Context, a *app.App, t *tlsx.Server, ln net.Listener, errc chan<- error, logger *slog.Logger) {
	go func() { errc <- a.Serve(t.Listener(ln)) }()
	switch t.Mode() {
	case tlsx.ModeFiles:
		hup := make(chan os.Signal, 1)
		signal.Notify(hup, syscall.SIGHUP) // registered before the log line below
		go func() {
			defer signal.Stop(hup)
			for {
				select {
				case <-ctx.Done():
					return
				case <-hup:
					if err := t.Reload(); err != nil {
						logger.Error("TLS certificate not reloaded; the previous one stays in use", "err", err)
					}
				}
			}
		}()
	case tlsx.ModeACME:
		go t.Prefetch(ctx)
	}
	logger.Info("HTTPS listener started", "tls_listen", ln.Addr().String(), "tls_mode", string(t.Mode()),
		"domains", strings.Join(t.Domains(), ","))
}
