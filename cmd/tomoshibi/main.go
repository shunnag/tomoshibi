// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"context"
	"errors"
	"flag"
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
	"github.com/shunnag/tomoshibi/internal/wire"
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
		if len(args) == 1 && args[0] == "defaults" {
			if err := config.WriteDefaults(stdout); err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			return 0
		}
		fmt.Fprintln(stderr, "usage: tomoshibi config defaults")
		return 2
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
  tomoshibi [serve] [--listen ADDR]... [--data DIR] [--read-timeout-s N] [--write-timeout-s N]
                   [--max-connections N] [--max-connections-per-ip N] [--idle-timeout-s N]
                   [--trusted-proxy CIDR]... [--min-free-bytes N] [--public-url URL]
                   [--tls-mode off|acme|files|selfsigned] [--tls-listen ADDR] [--tls-domain NAME]...
                   [--tls-email E] [--tls-cert F --tls-key F] [--acme-directory URL]
                   [--tls-redirect-ui=true|false] [--tls-hsts]
                                                    run the server (default command)
  tomoshibi version                                 print the version
  tomoshibi config defaults                         print every setting with its default

Offline commands: they open the server's data directory (--data DIR, default
./tomoshibi-data) and work only while the server is stopped.
  tomoshibi user create --email E --name N --password-stdin [--admin] [--user-key KEY]
                                                    create an account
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
	def := config.DefaultBootstrap()
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var listen listenFlag
	fs.Var(&listen, "listen", "address to listen on (host:port); repeat for several listeners (default "+
		strings.Join(def.HTTP.Listen, ",")+", falling back to "+config.FallbackListen+")")
	dataDir := fs.String("data", def.Storage.DataDir, "data directory")
	readTimeout := fs.Int("read-timeout-s", def.HTTP.ReadTimeoutS,
		fmt.Sprintf("read timeout for a request head and body in seconds (minimum %d)", int(wire.MinReadTimeout/time.Second)))
	writeTimeout := fs.Int("write-timeout-s", def.HTTP.WriteTimeoutS,
		fmt.Sprintf("write timeout for each response in seconds (minimum %d)", int(wire.MinWriteTimeout/time.Second)))
	maxConns := fs.Int("max-connections", def.HTTP.MaxConnections, "maximum number of open connections")
	maxPerIP := fs.Int("max-connections-per-ip", def.HTTP.MaxConnsPerIP,
		"maximum number of open connections from one address (0 = no limit; trusted proxies are exempt)")
	idleTimeout := fs.Int("idle-timeout-s", def.HTTP.IdleTimeoutS, "keep-alive idle timeout of web UI connections in seconds")
	var trusted listFlag
	fs.Var(&trusted, "trusted-proxy", "address or CIDR prefix of a trusted reverse proxy; repeat for several (see docs/dev/reverse-proxy.md)")
	minFree := fs.Int64("min-free-bytes", def.Storage.MinFreeBytes,
		"free space the data volume must keep; below it data sends are answered 507 (0 = off)")
	publicURL := fs.String("public-url", def.Server.PublicURL, "canonical origin of the web UI, e.g. https://tomoshibi.example.org (server.public_url; empty = the address the browser used, or https://<first --tls-domain> in acme mode)")
	tf := addTLSFlags(fs, def)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "tomoshibi serve: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if time.Duration(*readTimeout)*time.Second < wire.MinReadTimeout {
		// SPEC T17: slow devices pause for seconds; shorter timeouts drop them.
		fmt.Fprintf(stderr, "tomoshibi serve: --read-timeout-s must be at least %d\n", int(wire.MinReadTimeout/time.Second))
		return 2
	}
	if time.Duration(*writeTimeout)*time.Second < wire.MinWriteTimeout {
		// SPEC A5: every response has a write deadline; too short a one
		// cuts off large replies to slow links.
		fmt.Fprintf(stderr, "tomoshibi serve: --write-timeout-s must be at least %d\n", int(wire.MinWriteTimeout/time.Second))
		return 2
	}
	if *maxConns < 1 {
		fmt.Fprintln(stderr, "tomoshibi serve: --max-connections must be at least 1")
		return 2
	}
	if *minFree < 0 {
		fmt.Fprintln(stderr, "tomoshibi serve: --min-free-bytes must not be negative")
		return 2
	}
	if *maxPerIP < 0 {
		fmt.Fprintln(stderr, "tomoshibi serve: --max-connections-per-ip must not be negative")
		return 2
	}
	if *idleTimeout < 1 {
		fmt.Fprintln(stderr, "tomoshibi serve: --idle-timeout-s must be at least 1")
		return 2
	}
	proxies := append(append([]string{}, def.HTTP.TrustedProxies...), trusted...)
	if _, err := wire.ParseProxies(proxies); err != nil {
		fmt.Fprintf(stderr, "tomoshibi serve: --trusted-proxy: %v\n", err)
		return 2
	}
	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	abs, err := filepath.Abs(*dataDir)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	tcfg, err := tf.config(fs, abs, logger)
	if err != nil {
		fmt.Fprintf(stderr, "tomoshibi serve: %v\n", err)
		return 2
	}
	if *publicURL == "" {
		*publicURL = tlsx.DefaultPublicURL(tcfg)
	}
	tsrv, err := tlsx.New(tcfg)
	if err != nil {
		logger.Error("cannot set up TLS", "mode", string(tcfg.Mode), "err", err)
		return 1
	}

	a, err := app.New(ctx, app.Options{DataDir: abs, Version: version, Logger: logger,
		ReadTimeout: time.Duration(*readTimeout) * time.Second, WriteTimeout: time.Duration(*writeTimeout) * time.Second,
		MaxConnections: *maxConns, MaxConnectionsPerIP: *maxPerIP, IdleTimeout: time.Duration(*idleTimeout) * time.Second,
		TrustedProxies: proxies, MinFreeBytes: *minFree, PublicURL: *publicURL, TLS: tsrv})
	if err != nil {
		logger.Error("cannot open the data directory", "dir", abs, "err", err)
		return 1
	}
	defer func() { _ = a.Close() }()

	lns, err := openListeners(listen, def.HTTP.Listen, config.FallbackListen, stderr)
	if err != nil {
		logger.Error("cannot listen", "err", err)
		return 1
	}
	var tlsLn net.Listener
	if tsrv != nil {
		if tlsLn, err = tf.openTLSListener(stderr); err != nil {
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
