// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/shunnag/tomoshibi/internal/compat"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"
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
	// MaxConnections caps the connections open at a time on the listeners
	// passed to Serve (http.max_connections; 0 = no cap).
	MaxConnections int
}

// App is a running server instance.
type App struct {
	Store *sqlite.DB
	clock core.Clock
	log   *slog.Logger

	mu       sync.RWMutex
	settings config.Snapshot

	handler http.Handler
	srv     *http.Server
	conns   *wire.Conns
	pipe    *connListener
	once    sync.Once
}

// New opens the data directory (applying migrations) and builds the handler.
func New(ctx context.Context, o Options) (*App, error) {
	if o.Clock == nil {
		o.Clock = core.SystemClock{}
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	db, err := sqlite.Open(ctx, sqlite.Options{Dir: o.DataDir})
	if err != nil {
		return nil, err
	}
	a := &App{Store: db, clock: o.Clock, log: o.Logger, settings: config.Defaults()}
	if err := a.ReloadSettings(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	handlers := &compat.Handlers{
		Device: nil, // M1 W6: core.Device implementation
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
			}
		},
	}
	api := wire.HTTPHandler(handlers,
		func() int64 { return a.Settings().Int(config.KeyIngestMaxBodyBytes) },
		a.clock.Now)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.healthz)
	mux.HandleFunc("/api/t1/", notImplementedProblem)
	mux.Handle("/", webui.Handler())
	a.handler = wire.Dispatch(api, mux)
	a.srv = wire.NewServer(a.handler, wire.ServerConfig{
		ReadTimeout: o.ReadTimeout,
		ErrorLog:    slog.NewLogLogger(o.Logger.Handler(), slog.LevelDebug),
	})
	a.conns = wire.NewConns(o.MaxConnections)
	return a, nil
}

// Handler returns the composed HTTP handler.
func (a *App) Handler() http.Handler { return a.handler }

// Settings returns the current runtime settings snapshot.
func (a *App) Settings() config.Snapshot {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.settings
}

// ReloadSettings rebuilds the snapshot from the settings table. Unknown or
// invalid stored values are logged and ignored.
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
	a.mu.Lock()
	a.settings = s
	a.mu.Unlock()
	return nil
}

// Serve accepts connections on l until Shutdown, behind the wire layer
// (head repair, connection cap, lingering close). l is a listener that
// clients reach directly (SPEC T12a). Serve may run on several listeners at
// once.
func (a *App) Serve(l net.Listener) error {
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
// then for the lingering closes, all bounded by ctx.
func (a *App) Shutdown(ctx context.Context) error {
	if err := a.srv.Shutdown(ctx); err != nil {
		return err
	}
	return a.conns.Wait(ctx)
}

// Close stops the server and closes the store.
func (a *App) Close() error {
	_ = a.srv.Close()
	return a.Store.Close()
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

// notImplementedProblem answers the native API until M2 implements it, as an
// RFC 9457 problem document (the error model of api/openapi.yaml).
func notImplementedProblem(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(http.StatusNotImplemented)
	_, _ = w.Write([]byte(`{"type":"about:blank","title":"Not Implemented","status":501,"code":"not_implemented"}`))
}
