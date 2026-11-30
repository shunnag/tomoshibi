// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/compat"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/mailer"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"
	"github.com/shunnag/tomoshibi/internal/tlsx"
	"github.com/shunnag/tomoshibi/internal/webui"
	"github.com/shunnag/tomoshibi/internal/wire"
)

// Options configure New.
type Options struct {
	DataDir string
	Version string
	// Clock defaults to the system clock.
	Clock core.Clock
	// Logger defaults to slog.Default().
	Logger *slog.Logger
	// ReadTimeout bounds reading a request head and body (SPEC T17,
	// http.read_timeout_s; default 60 s). The command line enforces the
	// 30 s minimum; tests may use shorter values.
	ReadTimeout time.Duration
	// WriteTimeout bounds writing each response (SPEC A5,
	// http.write_timeout_s; default 60 s). The command line enforces the
	// 10 s minimum; tests may use shorter values.
	WriteTimeout time.Duration
	// MaxConnections caps the connections open at a time on the listeners
	// passed to Serve (http.max_connections; 0 = no cap). When the cap is
	// reached the oldest idle or head-less connection is given up, else the
	// oldest whose reply has made no write progress for
	// wire.DefaultWriteStall.
	MaxConnections int
	// MaxConnectionsPerIP caps the connections of one remote address
	// (http.max_connections_per_ip; 0 = no limit); trusted proxies are
	// exempt.
	MaxConnectionsPerIP int
	// TrustedProxies are the reverse proxies whose connections carry
	// forwarded traffic (http.trusted_proxies: CIDR prefixes or addresses):
	// no raw-space repair, no per-source connection limit, client address
	// from X-Forwarded-For (docs/dev/reverse-proxy.md).
	TrustedProxies []string
	// IdleTimeout bounds the wait for the next request on a kept-alive
	// connection (http.idle_timeout_s; default 30 s).
	IdleTimeout time.Duration
	// CounterFlushInterval is the period of the flush of the in-memory
	// rejection counters to the store (SPEC A5); 0 means
	// DefaultCounterFlushInterval. Shutdown and Close flush as well.
	CounterFlushInterval time.Duration
	// MinFreeBytes is the disk guard (storage.min_free_bytes): while the
	// data volume has less free space, ingest answers 507. 0 = off.
	MinFreeBytes int64
	// PublicURL is server.public_url, the canonical origin for the Origin
	// check and the Secure cookie decision (DESIGN 11.2); "" while unset.
	PublicURL string
	// PasswordParams are the argon2id parameters of new password hashes
	// (zero value: auth.DefaultParams); tests use cheap ones.
	PasswordParams auth.Params
	// --- m3-admin, m3-monitors ---
	// Mailer replaces the SMTP mailer built from the smtp.* settings; it
	// sends account e-mail and e-mail notification targets (tests).
	Mailer mailer.Mailer
	// --- end m3-admin, m3-monitors ---
	// TLS is the TLS mode of the HTTPS listener; nil while tls.mode is
	// off. Serve its Listener (or ServeConn its Conn) for HTTPS; its rules
	// for the web UI apply to every listener (see withTLS).
	TLS *tlsx.Server
	// SQLiteSynchronous and SQLiteReaders are storage.sqlite_synchronous
	// ("normal" or "full"; "" = normal) and storage.sqlite_readers (0 = 4).
	SQLiteSynchronous string
	SQLiteReaders     int
	// Pinned are the runtime settings given in tomoshibi.toml or the
	// environment (config.Loaded.Pinned): they override the stored values
	// and the admin settings page shows them read-only with their source.
	Pinned map[string]config.Pin
	// Sources names where the bootstrap settings came from
	// (config.Loaded.Sources; a key that is absent has its default). The
	// admin settings page shows them.
	Sources map[string]config.Source
	// --- fix-auth ---
	// loopbackTargets admits notification targets on the loopback address
	// (package tests, whose mock receivers listen on 127.0.0.1; the binary
	// has the hook only with the e2e build tag, loopback_e2e.go).
	loopbackTargets bool
	// --- end fix-auth ---
	// --- last-data ---
	// diskFree replaces the free-space measurement of backups and data
	// imports (package tests); nil = the volume's.
	diskFree func(dir string) (uint64, error)
	// --- end last-data ---
}

// DefaultCounterFlushInterval is the default period of the rejection
// counter flush (SPEC A5).
const DefaultCounterFlushInterval = 60 * time.Second

// App is a running server instance.
type App struct {
	Store *sqlite.DB
	clock core.Clock
	log   *slog.Logger

	mu       sync.RWMutex
	settings config.Snapshot
	pinned   map[string]config.Pin

	handler http.Handler
	srv     *http.Server
	conns   *wire.Conns
	pipe    *connListener
	once    sync.Once

	device    *core.DeviceService
	disk      *diskGuard
	native    nativeServices
	mon       *monitoring // --- m3-monitors ---
	jobs      *jobs       // --- fix-data: scheduled backups, retention, import purge (jobs.go) ---
	stopFlush chan struct{}
	flushDone chan struct{}
	stopOnce  sync.Once
}

// New opens the data directory (applying migrations) and builds the handler.
func New(ctx context.Context, o Options) (*App, error) {
	if o.Clock == nil {
		o.Clock = core.SystemClock{}
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	proxies, err := wire.ParseProxies(o.TrustedProxies)
	if err != nil {
		return nil, err
	}
	db, err := sqlite.Open(ctx, sqlite.Options{Dir: o.DataDir, Synchronous: o.SQLiteSynchronous, Readers: o.SQLiteReaders})
	if err != nil {
		return nil, err
	}
	a := &App{Store: db, clock: o.Clock, log: o.Logger, settings: config.Defaults(), pinned: o.Pinned,
		stopFlush: make(chan struct{}), flushDone: make(chan struct{})}
	if err := a.ReloadSettings(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	// ids.native_start, stored or pinned, applies from the start.
	db.Maintenance().SetNativeStart(a.Settings().Int(config.KeyIDsNativeStart))
	a.device = a.newDevice()
	a.disk = newDiskGuard(o.DataDir, o.MinFreeBytes, o.Logger)
	a.device.SetDiskGuard(a.disk.Low)
	native, err := a.newNative(o)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	handlers := &compat.Handlers{
		Device: a.withMonitors(a.withDefaultCharts(a.device)),
		Log:    o.Logger,
		Config: func() compat.Config {
			s := a.Settings()
			status := 429
			if s.String(config.KeyCompatDailyCapStatus) == "413" {
				status = 413
			}
			return compat.Config{
				TrailingNewline: s.Bool(config.KeyCompatTrailingNewline),
				DailyCapStatus:  status,
				MaxBodyBytes:    s.Int(config.KeyIngestMaxBodyBytes),
				MaxPoints:       int(s.Int(config.KeyIngestMaxPointsPerRequest)),
			}
		},
	}
	api := wire.HTTPHandler(handlers, wire.HandlerConfig{
		MaxBody:     func() int64 { return a.Settings().Int(config.KeyIngestMaxBodyBytes) },
		ParseBudget: func() int64 { return a.Settings().Int(config.KeyIngestParseBudgetBytes) },
		Now:         a.clock.Now,
		Log:         o.Logger,
		Proxies:     proxies,
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.healthz)
	mux.Handle(nativePrefix+"/", native)
	a.registerLegacy(mux) // --- m3-monitors ---
	mux.Handle("/", webui.Handler())
	a.handler = recoverPanics(o.Logger, wire.Dispatch(api, withTLS(mux, o.TLS, o.PublicURL)))
	a.srv = wire.NewServer(a.handler, wire.ServerConfig{
		ReadTimeout:  o.ReadTimeout,
		WriteTimeout: o.WriteTimeout,
		IdleTimeout:  o.IdleTimeout,
		ErrorLog:     log.New(&errorLog{log: o.Logger}, "", 0),
	})
	a.conns = wire.NewConns(wire.ConnLimits{Max: o.MaxConnections, PerSource: o.MaxConnectionsPerIP,
		Proxies: proxies, Log: o.Logger})
	interval := o.CounterFlushInterval
	if interval <= 0 {
		interval = DefaultCounterFlushInterval
	}
	go a.flushLoop(interval)
	a.startMonitoring() // --- m3-monitors ---
	a.startJobs(ctx)    // --- fix-data ---
	return a, nil
}

// flushLoop writes the in-memory rejection counters to the store every
// interval until stopFlush is closed (SPEC A5).
func (a *App) flushLoop(interval time.Duration) {
	defer close(a.flushDone)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			if err := a.FlushCounters(context.Background()); err != nil {
				a.log.Warn("rejection counters not flushed; kept for the next attempt", "err", err)
			}
		case <-a.stopFlush:
			return
		}
	}
}

// stopFlushLoop ends the periodic flush and waits for a flush in progress.
func (a *App) stopFlushLoop() {
	a.stopOnce.Do(func() { close(a.stopFlush) })
	<-a.flushDone
}

// FlushCounters writes the rejection counters gathered in memory since the
// last flush to the store in one write (SPEC A5). It runs every
// CounterFlushInterval and at Shutdown and Close.
func (a *App) FlushCounters(ctx context.Context) error {
	return a.device.FlushRejected(ctx)
}

// Handler returns the composed HTTP handler.
func (a *App) Handler() http.Handler { return a.handler }

// Settings returns the current runtime settings snapshot.
func (a *App) Settings() config.Snapshot {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.settings
}

// ReloadSettings rebuilds the snapshot from the settings table and applies
// the pinned settings over it. Unknown or invalid stored values are logged
// and ignored.
func (a *App) ReloadSettings(ctx context.Context) error {
	rows, err := a.Store.Settings().All(ctx)
	if err != nil {
		return err
	}
	s := config.Defaults()
	for _, row := range rows {
		var v any
		if err := json.Unmarshal([]byte(row.Value), &v); err != nil {
			a.log.Warn("ignoring stored setting", "key", row.Key, "err", err)
			continue
		}
		next, err := s.With(row.Key, v)
		if err != nil {
			a.log.Warn("ignoring stored setting", "key", row.Key, "err", err)
			continue
		}
		s = next
	}
	for key, p := range a.pinned {
		next, err := s.With(key, p.Value)
		if err != nil {
			a.log.Warn("ignoring pinned setting", "key", key, "source", p.Source.String(), "err", err)
			continue
		}
		s = next
	}
	a.mu.Lock()
	a.settings = s
	a.mu.Unlock()
	return nil
}

// Serve accepts connections on l until Shutdown, behind the wire layer
// (head repair, connection cap and per-source limit, lingering close). l
// is a listener that clients reach directly (SPEC T12a), except for the
// connections of trusted proxies. Serve may run on several listeners at
// once.
func (a *App) Serve(l net.Listener) error {
	a.noteListener(l.Addr()) // --- fix-auth: public_url warning ---
	err := a.srv.Serve(a.conns.Listener(l, wire.Options{Direct: true}))
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// ServeConn serves one already-accepted connection (in-process vectors use
// a pipe) through the same wire layer as Serve, as a direct listener. It
// returns immediately; the connection is closed by the server.
func (a *App) ServeConn(c net.Conn) {
	a.once.Do(func() {
		a.pipe = newConnListener()
		go func() { _ = a.srv.Serve(a.pipe) }()
	})
	a.pipe.inject(a.conns.Conn(c, wire.Options{Direct: true}))
}

// Shutdown stops accepting connections, waits for active requests and
// then for the lingering closes, all bounded by ctx, and flushes the
// rejection counters (also when ctx has ended).
func (a *App) Shutdown(ctx context.Context) error {
	err := a.srv.Shutdown(ctx)
	if err == nil {
		err = a.conns.Wait(ctx)
	}
	a.stopMonitoring() // --- m3-monitors ---
	a.stopJobs()       // --- fix-data ---
	a.stopFlushLoop()
	return errors.Join(err, a.FlushCounters(context.WithoutCancel(ctx)))
}

// Close stops the server, flushes the rejection counters and closes the
// store.
func (a *App) Close() error {
	_ = a.srv.Close()
	a.stopMonitoring() // --- m3-monitors ---
	a.stopJobs()       // --- fix-data ---
	a.stopFlushLoop()
	return errors.Join(a.FlushCounters(context.Background()), a.Store.Close())
}

func (a *App) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := a.Store.Maintenance().Ping(ctx); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("database unavailable\n"))
		return
	}
	_, _ = w.Write([]byte("ok\n"))
}
