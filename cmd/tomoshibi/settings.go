// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/shunnag/tomoshibi/internal/config"
)

// environ returns the process environment that the configuration is read
// from (variables TOMOSHIBI_<KEY>).
var environ = os.Environ

// serveFlagKeys maps every settings flag of serve (and "config show") to
// its setting key.
var serveFlagKeys = map[string]string{
	"data":                   config.KeyStorageDataDir,
	"min-free-bytes":         "storage.min_free_bytes",
	"listen":                 config.KeyHTTPListen,
	"tls-listen":             config.KeyHTTPTLSListen,
	"read-timeout-s":         "http.read_timeout_s",
	"write-timeout-s":        "http.write_timeout_s",
	"max-connections":        "http.max_connections",
	"max-connections-per-ip": "http.max_connections_per_ip",
	"idle-timeout-s":         "http.idle_timeout_s",
	"trusted-proxy":          "http.trusted_proxies",
	"tls-mode":               "tls.mode",
	"tls-domain":             "tls.domains",
	"tls-email":              "tls.email",
	"tls-cert":               "tls.cert",
	"tls-key":                "tls.key",
	"acme-directory":         "tls.acme_directory",
	"tls-redirect-ui":        "tls.redirect_ui",
	"tls-hsts":               "tls.hsts",
	"public-url":             "server.public_url",
	"log-level":              "log.level",
	"log-format":             "log.format",
}

// serveFlags are the flags of serve: the configuration file and one flag
// per bootstrap setting of serveFlagKeys. Flags outrank the environment,
// the file and the defaults (config.Load).
type serveFlags struct {
	fs     *flag.FlagSet
	config *string
	lists  map[string]func() []string // repeatable flags: their values
}

// addServeFlags defines the serve flags on fs. Their defaults are those of
// a bare binary; only the flags given on the command line count.
func addServeFlags(fs *flag.FlagSet) *serveFlags {
	def := config.DefaultBootstrap()
	sf := &serveFlags{fs: fs, lists: map[string]func() []string{}}
	sf.config = fs.String("config", "", "configuration file (TOML; default: <data>/"+config.FileName+" when it exists)")
	var listen listenFlag
	fs.Var(&listen, "listen", "address to listen on (host:port); repeat for several listeners (default "+
		strings.Join(def.HTTP.Listen, ",")+", falling back to "+config.FallbackListen+")")
	sf.lists["listen"] = func() []string { return listen }
	fs.String("data", def.Storage.DataDir, "data directory")
	fs.Int("read-timeout-s", def.HTTP.ReadTimeoutS,
		fmt.Sprintf("read timeout for a request head and body in seconds (minimum %d)", config.MinReadTimeoutS))
	fs.Int("write-timeout-s", def.HTTP.WriteTimeoutS,
		fmt.Sprintf("write timeout for each response in seconds (minimum %d)", config.MinWriteTimeoutS))
	fs.Int("max-connections", def.HTTP.MaxConnections, "maximum number of open connections")
	fs.Int("max-connections-per-ip", def.HTTP.MaxConnsPerIP,
		"maximum number of open connections from one address (0 = no limit; trusted proxies are exempt)")
	fs.Int("idle-timeout-s", def.HTTP.IdleTimeoutS, "keep-alive idle timeout of web UI connections in seconds")
	var trusted listFlag
	fs.Var(&trusted, "trusted-proxy", "address or CIDR prefix of a trusted reverse proxy; repeat for several (see docs/dev/reverse-proxy.md)")
	sf.lists["trusted-proxy"] = func() []string { return trusted }
	fs.Int64("min-free-bytes", def.Storage.MinFreeBytes,
		"free space the data volume must keep; below it data sends are answered 507 (0 = off)")
	fs.String("public-url", def.Server.PublicURL, "canonical origin of the web UI, e.g. https://tomoshibi.example.org (server.public_url; empty = the address the browser used, or https://<first --tls-domain> in acme mode)")
	fs.String("tls-mode", def.TLS.Mode,
		"HTTPS listener: off, acme (Let's Encrypt), files (--tls-cert and --tls-key, re-read on SIGHUP) or selfsigned (LAN; browsers warn)")
	domains := append(domainFlag(nil), def.TLS.Domains...)
	fs.Var(&domains, "tls-domain",
		"domain of the certificate; repeat for several (acme: DNS names, the first is the main one; selfsigned: names or IP addresses)")
	sf.lists["tls-domain"] = func() []string { return domains }
	fs.String("tls-email", def.TLS.Email, "contact e-mail address of the ACME account (optional)")
	fs.String("tls-cert", def.TLS.Cert, "PEM certificate chain file (--tls-mode files)")
	fs.String("tls-key", def.TLS.Key, "PEM private key file (--tls-mode files)")
	fs.String("tls-listen", def.HTTP.TLSListen,
		"HTTPS listen address while --tls-mode is not off (the default falls back to "+fallbackTLSListen+" when it cannot be bound)")
	fs.String("acme-directory", def.TLS.ACMEDirectory,
		"ACME directory URL (default: Let's Encrypt production; e.g. its staging directory for trials)")
	fs.Bool("tls-redirect-ui", def.TLS.RedirectUI,
		"answer plain-HTTP web UI and /api/t1 requests with a 308 redirect to https; /api/v2, ACME challenges and /healthz never are")
	fs.Bool("tls-hsts", def.TLS.HSTS,
		"send HSTS on HTTPS web UI responses (browsers then refuse plain HTTP to this host, also for browser-based senders)")
	fs.String("log-level", def.Log.Level, "log level: debug, info, warn or error")
	fs.String("log-format", def.Log.Format, "log format: text or json")
	return sf
}

// values returns the settings given on the command line.
func (sf *serveFlags) values() []config.FlagValue {
	var out []config.FlagValue
	sf.fs.Visit(func(fl *flag.Flag) {
		key, ok := serveFlagKeys[fl.Name]
		if !ok {
			return
		}
		v := config.FlagValue{Key: key, Flag: "--" + fl.Name}
		if list, ok := sf.lists[fl.Name]; ok {
			v.Values = append([]string{}, list()...)
		} else {
			v.Values = []string{fl.Value.String()}
		}
		out = append(out, v)
	})
	return out
}

// load reads the configuration of the parsed flags, the environment and
// the file. It prints the errors and returns nil when there are any.
func (sf *serveFlags) load(stderr io.Writer) *config.Loaded {
	l, err := config.Load(config.LoadOptions{File: *sf.config, Environ: environ(), Flags: sf.values()})
	if err != nil {
		printConfigError(stderr, err)
		return nil
	}
	return l
}

// printConfigError prints configuration errors in Japanese and English.
func printConfigError(w io.Writer, err error) {
	var errs config.Errors
	if errors.As(err, &errs) {
		fmt.Fprintln(w, errs.Error())
		return
	}
	fmt.Fprintf(w, "設定の誤り / configuration error: %v\n", err)
}

// newLogger returns the logger of the [log] settings (level and format).
func newLogger(w io.Writer, c config.LogConfig) *slog.Logger {
	var level slog.Level
	switch c.Level {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		level = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: level}
	if c.Format == "json" {
		return slog.New(slog.NewJSONHandler(w, opts))
	}
	return slog.New(slog.NewTextHandler(w, opts))
}

// logConfig logs where the configuration came from and its warnings.
func logConfig(logger *slog.Logger, l *config.Loaded) {
	if l.File != "" {
		logger.Info("configuration file read", "file", l.File)
	}
	for _, w := range l.Warnings {
		logger.Warn("configuration: "+w.String(), "ja", w.Japanese())
	}
	for key, p := range l.Pinned {
		logger.Info("runtime setting pinned (read-only in the admin settings page)", "key", key, "source", p.Source.String())
	}
}

// cmdConfig runs "tomoshibi config defaults" and "tomoshibi config show".
func cmdConfig(args []string, stdout, stderr io.Writer) int {
	const usageText = "usage: tomoshibi config defaults\n       tomoshibi config show [--config FILE] [serve flags]"
	if len(args) == 0 {
		fmt.Fprintln(stderr, usageText)
		return 2
	}
	switch args[0] {
	case "defaults":
		if len(args) != 1 {
			fmt.Fprintln(stderr, usageText)
			return 2
		}
		if err := config.WriteDefaults(stdout); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	case "show":
		fs := newFlagSet("config show", stderr)
		sf := addServeFlags(fs)
		if err := fs.Parse(args[1:]); err != nil {
			return parseStatus(err)
		}
		if fs.NArg() > 0 {
			fmt.Fprintf(stderr, "tomoshibi config show: unexpected argument %q\n", fs.Arg(0))
			return 2
		}
		l := sf.load(stderr)
		if l == nil {
			return 2
		}
		for _, w := range l.Warnings {
			fmt.Fprintf(stderr, "注意: %s\nwarning: %s\n", w.Japanese(), w.String())
		}
		if err := config.WriteEffective(stdout, l); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	fmt.Fprintln(stderr, usageText)
	return 2
}
