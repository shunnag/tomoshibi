// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	_ "time/tzdata" // instance time zones must work on hosts without zoneinfo

	"github.com/shunnag/tomoshibi/internal/app"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/tlsx"
	"github.com/shunnag/tomoshibi/internal/webui"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	// SIGINT or SIGTERM starts a graceful shutdown; once it has started, the
	// default handling is restored so that a second signal ends the process.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	go func() {
		<-ctx.Done()
		stop()
	}()
	code := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	cmd := "serve"
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "serve":
		return serve(ctx, args, stdout, stderr)
	case "version":
		fmt.Fprintf(stdout, "tomoshibi %s (%s %s/%s)\n", version, runtime.Version(), runtime.GOOS, runtime.GOARCH)
		return 0
	case "config":
		return cmdConfig(args, stdout, stderr)
	case "user":
		return cmdUser(ctx, args, stdin, stdout, stderr)
	case "channel":
		return cmdChannel(ctx, args, stdin, stdout, stderr)
	case "device-key":
		return cmdDeviceKey(ctx, args, stdout, stderr)
	case "export":
		return cmdExport(ctx, args, stdout, stderr)
	case "backup":
		return cmdBackup(ctx, args, stdout, stderr)
	case "help", "-h", "--help":
		usage(stdout)
		return 0
	}
	fmt.Fprintf(stderr, "tomoshibi: unknown command %q\n\n", cmd)
	usage(stderr)
	return 2
}

func usage(w io.Writer) {
	fmt.Fprint(w, `Usage:
  tomoshibi [serve] [--config FILE] [--listen ADDR]... [--data DIR] [--read-timeout-s N] [--write-timeout-s N]
                   [--max-connections N] [--max-connections-per-ip N] [--idle-timeout-s N]
                   [--trusted-proxy CIDR]... [--min-free-bytes N] [--public-url URL]
                   [--tls-mode off|acme|files|selfsigned] [--tls-listen ADDR] [--tls-domain NAME]...
                   [--tls-email E] [--tls-cert F --tls-key F] [--acme-directory URL]
                   [--tls-redirect-ui=true|false] [--tls-hsts] [--log-level L] [--log-format text|json]
                                                    run the server (default command)
  tomoshibi version                                 print the version
  tomoshibi config defaults                         print every setting with its default
  tomoshibi config show [--config FILE] [serve flags]
                                                    print the effective settings and where each comes from

Settings: flag > environment variable TOMOSHIBI_<KEY> (e.g. TOMOSHIBI_HTTP_LISTEN=:8080,
TOMOSHIBI_TLS_DOMAINS=a.example,b.example) > tomoshibi.toml (--config FILE, or else
<data>/tomoshibi.toml) > default. Runtime settings in the file or the environment are
pinned: they apply and the admin settings page shows them read-only.

Offline commands: they open the server's data directory (--data DIR, default
./tomoshibi-data) and work only while the server is stopped.
  tomoshibi user create --email E --name N --password-stdin [--admin] [--user-key KEY]
                                                    create an account
  tomoshibi user password --email E --password-stdin
                                                    set a new password (every session of the user ends)
  tomoshibi channel create --owner E [--id N --write-key K [--read-key K]] [--name S] [--field dN=S]...
                                                    create a channel, or import one with its id and keys
  tomoshibi channel import --file F|- [--dry-run]   import channels from a CSV or JSON manifest (all or nothing)
  tomoshibi channel list [--owner E]                list channels with their keys
  tomoshibi device-key add --channel N KEY          add a device key to a channel
  tomoshibi export csv --channel N [--from T] [--to T] [--time local|utc] [--out F]
                                                    write a channel's data as CSV (default: standard output)
`)
}

// shutdownTimeout bounds the graceful shutdown after SIGINT or SIGTERM.
const shutdownTimeout = 10 * time.Second

// listFlag collects a repeated flag.
type listFlag []string

func (l *listFlag) String() string { return strings.Join(*l, ",") }

func (l *listFlag) Set(s string) error {
	if strings.TrimSpace(s) == "" {
		return errors.New("empty value")
	}
	*l = append(*l, s)
	return nil
}

// listenFlag collects repeated --listen flags.
type listenFlag []string

func (l *listenFlag) String() string { return strings.Join(*l, ",") }

func (l *listenFlag) Set(s string) error {
	if s == "" {
		return errors.New("empty address")
	}
	*l = append(*l, s)
	return nil
}

func serve(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("serve", stderr)
	sf := addServeFlags(fs)
	if err := fs.Parse(args); err != nil {
		return parseStatus(err)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "tomoshibi serve: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	cfg := sf.load(stderr)
	if cfg == nil {
		return 2
	}
	b := cfg.Bootstrap
	logger := newLogger(stderr, b.Log)
	logConfig(logger, cfg)
	abs, err := filepath.Abs(b.Storage.DataDir)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	tcfg, err := tlsConfig(cfg, abs, logger)
	if err != nil {
		printConfigError(stderr, err)
		return 2
	}
	publicURL := b.Server.PublicURL
	if publicURL == "" {
		publicURL = tlsx.DefaultPublicURL(tcfg)
	}
	tsrv, err := tlsx.New(tcfg)
	if err != nil {
		logger.Error("cannot set up TLS", "mode", string(tcfg.Mode), "err", err)
		return 1
	}

	a, err := app.New(ctx, app.Options{DataDir: abs, Version: version, Logger: logger,
		ReadTimeout: time.Duration(b.HTTP.ReadTimeoutS) * time.Second, WriteTimeout: time.Duration(b.HTTP.WriteTimeoutS) * time.Second,
		MaxConnections: b.HTTP.MaxConnections, MaxConnectionsPerIP: b.HTTP.MaxConnsPerIP, IdleTimeout: time.Duration(b.HTTP.IdleTimeoutS) * time.Second,
		TrustedProxies: b.HTTP.TrustedProxies, MinFreeBytes: b.Storage.MinFreeBytes, PublicURL: publicURL, TLS: tsrv,
		SQLiteSynchronous: b.Storage.SQLiteSynchronous, SQLiteReaders: b.Storage.SQLiteReaders,
		Pinned: cfg.Pinned, Sources: cfg.Sources})
	if err != nil {
		logger.Error("cannot open the data directory", "dir", abs, "err", err)
		return 1
	}
	defer func() { _ = a.Close() }()

	// Only the default addresses fall back to another port; an address
	// given by flag, environment or file must be bound as it is.
	var explicit []string
	if cfg.Explicit(config.KeyHTTPListen) {
		explicit = b.HTTP.Listen
	}
	lns, err := openListeners(explicit, config.DefaultBootstrap().HTTP.Listen, config.FallbackListen, stderr)
	if err != nil {
		logger.Error("cannot listen", "err", err)
		return 1
	}
	var tlsLn net.Listener
	if tsrv != nil {
		if tlsLn, err = openTLSListener(b.HTTP.TLSListen, cfg.Explicit(config.KeyHTTPTLSListen), stderr); err != nil {
			for _, ln := range lns {
				_ = ln.Close()
			}
			logger.Error("cannot listen for HTTPS", "err", err)
			return 1
		}
	}
	addrs := make([]string, len(lns))
	for i, ln := range lns {
		addrs[i] = ln.Addr().String()
	}
	logger.Info("tomoshibi started", "version", version, "listen", strings.Join(addrs, ","), "data", abs, "web_ui", webui.HasBundle())
	announceSetup(ctx, a, logger, addrs, abs)

	errc := make(chan error, len(lns)+1)
	for _, ln := range lns {
		go func() { errc <- a.Serve(ln) }()
	}
	if tlsLn != nil {
		serveHTTPS(ctx, a, tsrv, tlsLn, errc, logger)
	}
	select {
	case err := <-errc:
		// A listener failed (Serve returns nil only after Shutdown).
		logger.Error("server stopped", "err", err)
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		_ = a.Shutdown(shutdownCtx)
		return 1
	case <-ctx.Done():
		logger.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := a.Shutdown(shutdownCtx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
			logger.Error("shutdown", "err", err)
		}
		logger.Info("tomoshibi stopped")
	}
	return 0
}

// announceSetup prints the one-time setup code while the instance has no
// administrator (DESIGN 11.2): open /setup in a browser and enter it.
func announceSetup(ctx context.Context, a *app.App, logger *slog.Logger, addrs []string, dataDir string) {
	code, needed, err := a.SetupCode(ctx)
	if err != nil {
		logger.Error("cannot check whether the first-run setup is needed", "err", err)
		return
	}
	if !needed {
		return
	}
	urls := make([]string, len(addrs))
	for i, addr := range addrs {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			urls[i] = addr
			continue
		}
		if ip := net.ParseIP(host); ip == nil || ip.IsUnspecified() {
			host = "localhost"
		}
		urls[i] = "http://" + net.JoinHostPort(host, port) + "/setup"
	}
	logger.Warn("first-run setup: open the setup page and enter the setup code (初回セットアップ: セットアップ画面を開き、このコードを入力してください)",
		"setup_code", code, "url", strings.Join(urls, " "), "file", filepath.Join(dataDir, app.SetupCodeFile))
}

// openListeners binds every explicit address, or else the default ones.
// A default that cannot be bound (port 80 needs privileges on many systems,
// DESIGN 4.2) is replaced by fallback with a prominent warning; an
// explicit address that cannot be bound is an error.
func openListeners(explicit, defaults []string, fallback string, stderr io.Writer) ([]net.Listener, error) {
	var lns []net.Listener
	fail := func(err error) ([]net.Listener, error) {
		for _, ln := range lns {
			_ = ln.Close()
		}
		return nil, err
	}
	if len(explicit) > 0 {
		for _, addr := range explicit {
			ln, err := net.Listen("tcp", addr)
			if err != nil {
				return fail(err)
			}
			lns = append(lns, ln)
		}
		return lns, nil
	}
	for _, addr := range defaults {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			fmt.Fprintf(stderr, "\n*** ポート %s を使えません (%v)。代わりに %s で待ち受けます。デバイスからの送信にはポート 80 が必要です。\n", addr, err, fallback)
			fmt.Fprintf(stderr, "*** Cannot listen on %s (%v); using %s instead. Devices need port 80.\n\n", addr, err, fallback)
			if ln, err = net.Listen("tcp", fallback); err != nil {
				return fail(err)
			}
		}
		lns = append(lns, ln)
	}
	return lns, nil
}
