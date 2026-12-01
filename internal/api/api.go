// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/shunnag/tomoshibi/internal/api/account"
	"github.com/shunnag/tomoshibi/internal/api/admin"
	"github.com/shunnag/tomoshibi/internal/api/boards"
	"github.com/shunnag/tomoshibi/internal/api/channels"
	"github.com/shunnag/tomoshibi/internal/api/httpx"
	"github.com/shunnag/tomoshibi/internal/api/imports"
	"github.com/shunnag/tomoshibi/internal/api/monitors"
	"github.com/shunnag/tomoshibi/internal/api/notifyapi"
	"github.com/shunnag/tomoshibi/internal/api/sharing"
	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/importer"
	"github.com/shunnag/tomoshibi/internal/mailer"
)

// Prefix is the path of the native API.
const Prefix = "/api/t1"

// Deps are the services behind the native API.
type Deps struct {
	Auth     *auth.Service
	Settings core.SettingsSource
	Reload   func(context.Context) error
	Channels core.Channels
	Export   channels.Exporter
	Points   core.Points // series, point edits (charts) and DELETE /channels/{ch}/points (boards)
	Boards   boards.Service
	Guard    httpx.Guard
	Version  string
	Log      *slog.Logger
	// --- m3-admin ---
	// Mailer sends account e-mail (nil = none); Admin serves /admin/*;
	// Imports runs the CSV data import of channels.
	Mailer  mailer.Mailer
	Admin   *admin.Handlers
	Imports *importer.DataImports
	// --- end m3-admin ---
	// --- m3-monitors ---
	Monitors monitors.Service  // receive and data monitors
	Targets  notifyapi.Service // notification targets
	Shares   sharing.Service   // board sharing, gallery, kiosk links
	// --- end m3-monitors ---
	// --- fix-auth ---
	// ClientAddr names the client of a request for the web throttles and
	// the session list, trusted reverse proxies evaluated
	// (wire.Proxies.ClientAddr); nil = the direct peer.
	ClientAddr func(*http.Request) string
	// --- end fix-auth ---
}

// New returns the handler of everything below /api/t1: the guard (CSRF
// and origin rules, no-store), session resolution and the routes of each
// resource group. Paths that no group serves yet answer 501
// not_implemented as a problem document.
func New(d Deps) http.Handler {
	rt := httpx.NewRouter(Prefix, http.HandlerFunc(notImplemented))
	(&account.Handlers{Auth: d.Auth, Settings: d.Settings, Reload: d.Reload, Version: d.Version, Guard: d.Guard,
		Mailer: d.Mailer, Log: d.Log}).Register(rt)
	(&channels.Handlers{Channels: d.Channels, Export: d.Export, Points: d.Points, Log: d.Log}).Register(rt)
	(&boards.Handlers{Boards: d.Boards}).Register(rt)
	// --- charts: point edits and series reads (SPEC 4.7) ---
	(&channels.PointHandlers{Points: d.Points}).Register(rt)
	// --- end charts ---
	// --- m3-admin ---
	if d.Admin != nil {
		d.Admin.Register(rt)
	}
	if d.Imports != nil {
		(&imports.Handlers{Imports: d.Imports}).Register(rt)
	}
	// --- end m3-admin ---
	// --- m3-monitors ---
	(&monitors.Handlers{Monitors: d.Monitors}).Register(rt)
	(&notifyapi.Handlers{Targets: d.Targets}).Register(rt)
	(&sharing.Handlers{Shares: d.Shares, Sessions: d.Auth, Guard: d.Guard}).Register(rt)
	// --- end m3-monitors ---
	// Documented operations that no package serves yet answer 501 like
	// every other unserved path, not 405 from a path that has other
	// methods. A package that implements one removes it here (a second
	// registration panics at startup).
	for _, op := range [][2]string{
		{"DELETE", "/me"}, {"POST", "/me/email"},
		{"GET", "/channels/{ch}/points"}, {"GET", "/channels/{ch}/diagnostics"},
		{"GET", "/admin/channels"}, {"POST", "/admin/import/boards"},
	} {
		rt.Handle(op[0], op[1], notImplemented)
	}
	return d.Guard.Wrap(httpx.WithClientAddr(d.ClientAddr, httpx.WithSession(d.Auth, d.Guard, rt)))
}

func notImplemented(w http.ResponseWriter, r *http.Request) {
	httpx.WriteProblem(w, httpx.NewProblem(http.StatusNotImplemented, httpx.CodeNotImplemented, ""))
}
