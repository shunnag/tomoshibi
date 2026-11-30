// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"context"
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

// tlsKeys are the settings that decide the TLS mode's configuration.
var tlsKeys = []string{"tls.mode", "tls.domains", "tls.cert", "tls.key", "tls.acme_directory"}

// tlsConfig returns the tlsx configuration of the [tls] settings.
func tlsConfig(cfg *config.Loaded, dataDir string, logger *slog.Logger) (tlsx.Config, error) {
	t := cfg.Bootstrap.TLS
	mode, err := tlsx.ParseMode(t.Mode)
	if err != nil {
		return tlsx.Config{}, config.Errors{cfg.Invalid("tls.mode", err.Error(), "TLS の方式が正しくありません: "+err.Error())}
	}
	c := tlsx.Config{Mode: mode, Domains: t.Domains, Email: t.Email, CertFile: t.Cert, KeyFile: t.Key,
		ACMEDirectory: t.ACMEDirectory, DataDir: dataDir, RedirectUI: t.RedirectUI, HSTS: t.HSTS, Log: logger}
	if err := c.Validate(); err != nil {
		// Name where the TLS settings came from.
		var en, ja []string
		for _, k := range tlsKeys[1:] {
			if cfg.Explicit(k) {
				en = append(en, k+": "+cfg.Source(k).String())
				ja = append(ja, k+": "+cfg.Source(k).Japanese())
			}
		}
		e, j := err.Error(), "TLS の設定が正しくありません: "+err.Error()
		if len(en) > 0 {
			e += " (" + strings.Join(en, "; ") + ")"
			j += "（" + strings.Join(ja, "、") + "）"
		}
		return c, config.Errors{cfg.Invalid("tls.mode", e, j)}
	}
	// http.tls_listen alone does not warn: the container image sets it
	// for every start.
	if mode == tlsx.ModeOff && (len(t.Domains) > 0 || t.Cert != "" || t.Key != "") {
		logger.Warn("TLS settings are ignored while tls.mode is off", "tls_domains", strings.Join(t.Domains, ","),
			"tls_cert", t.Cert != "", "tls_key", t.Key != "")
	}
	return c, nil
}

// openTLSListener binds the HTTPS address. The default address falls back
// to fallbackTLSListen with a warning; an explicit one (flag, environment
// or file) that cannot be bound is an error.
func openTLSListener(addr string, explicit bool, stderr io.Writer) (net.Listener, error) {
	ln, err := net.Listen("tcp", addr)
	if err == nil || explicit {
		return ln, err
	}
	fmt.Fprintf(stderr, "\n*** ポート %s を使えません (%v)。HTTPS は代わりに %s で待ち受けます。\n", addr, err, fallbackTLSListen)
	fmt.Fprintf(stderr, "*** 画面の https への転送先はポート 443 のままです。--public-url https://<ホスト名>%s を指定するか、--tls-redirect-ui=false にしてください。\n", fallbackTLSListen)
	fmt.Fprintf(stderr, "*** Cannot listen on %s (%v); HTTPS uses %s instead.\n", addr, err, fallbackTLSListen)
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
