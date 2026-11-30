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
	"syscall"
	"time"

	_ "time/tzdata" // instance time zones must work on hosts without zoneinfo

	"github.com/shunnag/tomoshibi/internal/app"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/webui"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	cmd := "serve"
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "serve":
		return serve(args, stdout, stderr)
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
  tomoshibi [serve] [--listen ADDR] [--data DIR]   run the server (default command)
  tomoshibi version                                 print the version
  tomoshibi config defaults                         print every setting with its default
`)
}

func serve(args []string, stdout, stderr io.Writer) int {
	def := config.DefaultBootstrap()
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	listen := fs.String("listen", def.HTTP.Listen[0], "address to listen on (host:port)")
	dataDir := fs.String("data", def.Storage.DataDir, "data directory")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	listenSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "listen" {
			listenSet = true
		}
	})
	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	abs, err := filepath.Abs(*dataDir)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	a, err := app.New(ctx, app.Options{DataDir: abs, Version: version, Logger: logger,
		ReadTimeout: time.Duration(def.HTTP.ReadTimeoutS) * time.Second})
	if err != nil {
		logger.Error("cannot open the data directory", "dir", abs, "err", err)
		return 1
	}
	defer func() { _ = a.Close() }()

	ln, err := net.Listen("tcp", *listen)
	if err != nil && !listenSet {
		// DESIGN 4.2: port 80 needs privileges on many systems.
		fmt.Fprintf(stderr, "\n*** ポート %s を使えません (%v)。代わりに %s で待ち受けます。デバイスからの送信にはポート 80 が必要です。\n", *listen, err, config.FallbackListen)
		fmt.Fprintf(stderr, "*** Cannot listen on %s (%v); using %s instead. Devices need port 80.\n\n", *listen, err, config.FallbackListen)
		ln, err = net.Listen("tcp", config.FallbackListen)
	}
	if err != nil {
		logger.Error("cannot listen", "addr", *listen, "err", err)
		return 1
	}
	logger.Info("tomoshibi started", "version", version, "listen", ln.Addr().String(), "data", abs, "web_ui", webui.HasBundle())

	errc := make(chan error, 1)
	go func() { errc <- a.Serve(ln) }()
	select {
	case err := <-errc:
		if err != nil {
			logger.Error("server stopped", "err", err)
			return 1
		}
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := a.Shutdown(shutdownCtx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
			logger.Error("shutdown", "err", err)
		}
		logger.Info("tomoshibi stopped")
	}
	return 0
}
