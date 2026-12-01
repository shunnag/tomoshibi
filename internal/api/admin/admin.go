// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package admin

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/shunnag/tomoshibi/internal/api/httpx"
	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/backup"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/mailer"
	"github.com/shunnag/tomoshibi/internal/store"
)

// BootstrapValue is a read-only setting of the bootstrap tier (DESIGN
// 15.2: flags, environment or tomoshibi.toml; changed only by a restart).
type BootstrapValue struct {
	Key   string
	Value any // bool, int64, string or []string
	Doc   string
	// Source is where the value came from; the zero value is the default.
	Source config.Source
}

// Handlers serves the administrator endpoints. Every route requires a
// full session of a user with the role admin: 401 without a session, 403
// for members and viewers.
type Handlers struct {
	Store    store.Store
	Auth     *auth.Service
	Settings core.SettingsSource
	// Reload rebuilds the runtime settings after a change.
	Reload func(context.Context) error
	// Seal encrypts the value of a setting marked Secret before it is
	// stored (DESIGN 11.4).
	Seal func(plain string) (string, error)
	// Pinned are the runtime settings given in tomoshibi.toml or the
	// environment, with their source: they cannot be changed here.
	Pinned    map[string]config.Source
	Mailer    mailer.Mailer
	Backups   *backup.Manager
	Bootstrap []BootstrapValue
	// PublicURL is server.public_url (nil while unset): mailed links use
	// it; links shown to the administrator fall back to the request's own
	// origin.
	PublicURL *url.URL
	DataDir   string
	// FreeBytes measures the free space of the data volume.
	FreeBytes func(dir string) (uint64, error)
	Version   string
	Started   time.Time
	Clock     core.Clock
	Log       *slog.Logger
	// --- fix-auth ---
	// PublicURLWarning reports that server.public_url is unset while a
	// listener other hosts can reach is served (nil = never).
	PublicURLWarning func() bool
	// --- end fix-auth ---
	// --- last-data ---
	// RetentionWarnings returns the conditions of the retention pruner
	// for the system page (components/schemas/SystemInfo
	// retentionWarnings; nil = none).
	RetentionWarnings func() []string
	// --- end last-data ---
}

// Register adds the routes to r.
func (h *Handlers) Register(r *httpx.Router) {
	r.Handle("GET", "/admin/users", h.admin(h.listUsers))
	r.Handle("POST", "/admin/users", h.admin(h.createUser))
	r.Handle("PATCH", "/admin/users/{id}", h.admin(h.patchUser))
	r.Handle("DELETE", "/admin/users/{id}", h.admin(h.deleteUser))
	r.Handle("POST", "/admin/users/{id}/reset-link", h.admin(h.resetLink))
	r.Handle("POST", "/admin/invites", h.admin(h.invite))
	r.Handle("GET", "/admin/settings", h.admin(h.getSettings))
	r.Handle("PATCH", "/admin/settings", h.admin(h.patchSettings))
	r.Handle("POST", "/admin/smtp/test", h.admin(h.smtpTest))
	r.Handle("GET", "/admin/system", h.admin(h.system))
	r.Handle("GET", "/admin/backups", h.admin(h.listBackups))
	r.Handle("POST", "/admin/backups", h.admin(h.createBackup))
	r.Handle("GET", "/admin/backups/{name}", h.admin(h.getBackup))
	r.Handle("DELETE", "/admin/backups/{name}", h.admin(h.deleteBackup))
	r.Handle("POST", "/admin/import/channels", h.admin(h.importChannels))
}

// admin wraps an administrator-only handler.
func (h *Handlers) admin(next func(http.ResponseWriter, *http.Request, httpx.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := httpx.RequireUser(w, r)
		if !ok {
			return
		}
		if p.User.Role != domain.RoleAdmin {
			httpx.WriteError(w, r, core.ErrForbidden)
			return
		}
		next(w, r, p)
	}
}

// pathID reads a positive {id} path value; anything else names nothing.
func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, core.ErrNotFound
	}
	return id, nil
}

// conflict answers 409 with a reason.
func conflict(w http.ResponseWriter, detail string) {
	httpx.WriteProblem(w, httpx.NewProblem(http.StatusConflict, httpx.CodeConflict, detail))
}

// linkTo returns the absolute URL of an SPA path for the administrator:
// below server.public_url, or else the origin the request came from (the
// guard has checked it against the browser's Origin).
func (h *Handlers) linkTo(r *http.Request, path string) string {
	if h.PublicURL != nil && h.PublicURL.Host != "" {
		return h.PublicURL.Scheme + "://" + h.PublicURL.Host + path
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host + path
}

// canMail reports whether links can be mailed: SMTP is configured and the
// canonical origin is known (links are never built from the Host header).
func (h *Handlers) canMail() bool {
	return h.Mailer != nil && h.Mailer.Configured() && h.PublicURL != nil && h.PublicURL.Host != ""
}

func (h *Handlers) instanceName() string {
	return h.Settings.Settings().String("instance.name")
}
