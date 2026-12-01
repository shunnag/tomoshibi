// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package account

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/shunnag/tomoshibi/internal/api/httpx"
	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/mailer"
)

// Handlers serves GET /meta, POST /setup, the session endpoints and the
// account endpoints (sign-up, activation, password reset, invitations,
// profile, password, user key, sessions).
type Handlers struct {
	Auth     *auth.Service
	Settings core.SettingsSource
	// Reload rebuilds the runtime settings after the setup stored the time
	// zone and map choice.
	Reload  func(context.Context) error
	Version string
	Guard   httpx.Guard
	// Mailer sends activation and reset links (nil = no e-mail).
	Mailer mailer.Mailer
	Log    *slog.Logger
}

func (h *Handlers) log() *slog.Logger {
	if h.Log == nil {
		return slog.Default()
	}
	return h.Log
}

// Register adds the routes to r.
func (h *Handlers) Register(r *httpx.Router) {
	r.Handle("GET", "/meta", h.meta)
	r.Handle("POST", "/setup", h.setup)
	r.Handle("POST", "/session", h.login)
	r.Handle("GET", "/session", h.session)
	r.Handle("DELETE", "/session", h.logout)
	r.Handle("GET", "/me", h.me)
	r.Handle("PATCH", "/me", h.patchMe)
	r.Handle("POST", "/me/password", h.changePassword)
	r.Handle("GET", "/me/user-key", h.userKey)
	r.Handle("POST", "/me/user-key", h.regenerateUserKey)
	r.Handle("GET", "/me/sessions", h.listSessions)
	r.Handle("DELETE", "/me/sessions/{id}", h.revokeSession)
	r.Handle("POST", "/signup", h.signup)
	r.Handle("POST", "/signup/activate", h.activate)
	r.Handle("POST", "/password/forgot", h.forgot)
	r.Handle("POST", "/password/reset", h.reset)
	r.Handle("POST", "/invites/accept", h.acceptInvite)
}

type metaJSON struct {
	Name          string       `json:"name"`
	Version       string       `json:"version"`
	Locales       []string     `json:"locales"`
	DefaultLocale string       `json:"defaultLocale"`
	Timezone      string       `json:"timezone"`
	Signup        string       `json:"signup"`
	SetupNeeded   bool         `json:"setupNeeded"`
	SMTP          bool         `json:"smtp"`
	MailLinks     bool         `json:"mailLinks"`
	Map           mapJSON      `json:"map"`
	Limits        limitsJSON   `json:"limits"`
	Features      featuresJSON `json:"features"`
}

type mapJSON struct {
	Tiles         string `json:"tiles"`
	TileURL       string `json:"tileUrl"`
	Attribution   string `json:"attribution"`
	MaxZoom       int64  `json:"maxZoom"`
	DefaultCenter string `json:"defaultCenter"`
}

type limitsJSON struct {
	MaxCh             int64 `json:"maxCh"`
	MaxBd             int64 `json:"maxBd"`
	MaxCharts         int64 `json:"maxCharts"`
	MaxNtf            int64 `json:"maxNtf"`
	DevkeysPerChannel int64 `json:"devkeysPerChannel"`
	ReadMaxRows       int64 `json:"readMaxRows"`
	PollMinS          int64 `json:"pollMinS"`
	PollMaxS          int64 `json:"pollMaxS"`
}

type featuresJSON struct {
	Gallery      bool `json:"gallery"`
	PublicBoards bool `json:"publicBoards"`
	RequireLogin bool `json:"requireLogin"`
}

func (h *Handlers) meta(w http.ResponseWriter, r *http.Request) {
	needed, err := h.Auth.SetupNeeded(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s := h.Settings.Settings()
	httpx.WriteJSON(w, http.StatusOK, metaJSON{
		Name: s.String(config.KeyInstanceName), Version: h.Version, Locales: []string{"ja", "en"},
		DefaultLocale: s.String(config.KeyInstanceDefaultLocale), Timezone: s.String(config.KeyInstanceTimezone),
		Signup:      s.String(config.KeyAuthSignup),
		SetupNeeded: needed, SMTP: h.smtpConfigured(s), MailLinks: h.canMail(),
		Map: mapJSON{Tiles: s.String(config.KeyMapTiles), TileURL: s.String(config.KeyMapTileURL),
			Attribution: s.String(config.KeyMapAttribution), MaxZoom: s.Int(config.KeyMapMaxZoom),
			DefaultCenter: s.String(config.KeyMapDefaultCenter)},
		Limits: limitsJSON{MaxCh: s.Int(config.KeyQuotaMaxCh), MaxBd: s.Int(config.KeyQuotaMaxBd),
			MaxCharts: s.Int(config.KeyQuotaMaxCharts), MaxNtf: s.Int(config.KeyQuotaMaxNtf),
			DevkeysPerChannel: s.Int(config.KeyQuotaDevkeysPerChannel), ReadMaxRows: s.Int(config.KeyReadMaxRows),
			PollMinS: s.Int(config.KeyUIPollMinS), PollMaxS: s.Int(config.KeyUIPollMaxS)},
		Features: featuresJSON{Gallery: s.Bool(config.KeyPublicGallery), PublicBoards: s.Bool(config.KeyPublicBoards),
			RequireLogin: s.Bool(config.KeyPublicRequireLogin)},
	})
}

// meJSON is components/schemas/Me.
type meJSON struct {
	ID         int64   `json:"id"`
	Email      string  `json:"email"`
	Name       string  `json:"name"`
	Role       string  `json:"role"`
	Locale     string  `json:"locale"`
	HasUserKey bool    `json:"hasUserKey"`
	Created    string  `json:"created"`
	LastLogin  *string `json:"lastLogin"`
}

func me(u domain.User) meJSON {
	m := meJSON{ID: u.ID, Email: u.Email, Name: u.Name, Role: string(u.Role), Locale: u.Locale,
		HasUserKey: u.UserKey != "", Created: httpx.Time(u.Created)}
	if m.Locale != "en" {
		m.Locale = "ja"
	}
	if u.LastLogin != nil {
		t := httpx.Time(*u.LastLogin)
		m.LastLogin = &t
	}
	return m
}

// sessionJSON is components/schemas/Session.
type sessionJSON struct {
	User    *meJSON `json:"user"`
	Kind    string  `json:"kind"`
	Board   *int64  `json:"board,omitempty"`
	Expires string  `json:"expires"`
}

func sessionOf(s domain.Session, u domain.User) sessionJSON {
	out := sessionJSON{Kind: string(s.Kind), Expires: httpx.Time(s.Expires)}
	if s.Kind == domain.SessionFull {
		m := me(u)
		out.User = &m
	}
	if s.BoardID != 0 {
		b := s.BoardID
		out.Board = &b
	}
	return out
}

// startSession ends the browser's previous session (rotation), starts a
// new one and sets its cookie.
func (h *Handlers) startSession(w http.ResponseWriter, r *http.Request, u domain.User) (domain.Session, error) {
	if old := httpx.SessionToken(r, h.Guard.Secure(r)); old != "" {
		_ = h.Auth.EndSession(r.Context(), old)
	}
	token, sess, err := h.Auth.StartSession(r.Context(), u.ID, httpx.Source(r), r.UserAgent())
	if err != nil {
		return domain.Session{}, err
	}
	httpx.SetSessionCookie(w, token, h.Auth.Now(), h.Auth.AbsoluteExpiry(sess), h.Guard.Secure(r))
	return sess, nil
}

type setupRequest struct {
	Code     *string `json:"code"`
	Email    *string `json:"email"`
	Password *string `json:"password"`
	Name     string  `json:"name"`
	Timezone string  `json:"timezone"`
	MapTiles string  `json:"mapTiles"`
}

// required reports the members that are missing (sorted by name).
func required(members map[string]*string) error {
	var bad []domain.FieldError
	for _, name := range []string{"code", "email", "password"} {
		if v, ok := members[name]; ok && v == nil {
			bad = append(bad, domain.FieldError{Field: name, Code: "required", Message: "required"})
		}
	}
	if len(bad) > 0 {
		return &domain.InvalidError{Fields: bad}
	}
	return nil
}

// --- fix-auth: setup host ---

// CodeSetupHost is the problem code of a setup refused for its Host.
const CodeSetupHost = "setup_host"

// setupHostAllowed reports whether the first-run setup may be completed at
// the host r names: an IP address literal, localhost (or a name below
// .localhost) or the host of server.public_url. While public_url is unset
// the origin rule compares Origin with the request's own Host, so a page
// on a DNS-rebinding domain would be same-origin with this instance; such
// a name is none of these. Together with the guard (Origin or
// Sec-Fetch-Site, when sent, must be same-origin) the setup is same-origin
// with a known host.
func (h *Handlers) setupHostAllowed(r *http.Request) bool {
	host := r.Host
	if hp, _, err := net.SplitHostPort(host); err == nil {
		host = hp
	}
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")), ".")
	switch {
	case host == "":
		return false
	case host == "localhost" || strings.HasSuffix(host, ".localhost"):
		return true
	case h.Guard.PublicURL != nil && strings.EqualFold(h.Guard.PublicURL.Hostname(), host):
		return true
	}
	_, err := netip.ParseAddr(host)
	return err == nil
}

// --- end fix-auth ---

func (h *Handlers) setup(w http.ResponseWriter, r *http.Request) {
	if !h.setupHostAllowed(r) { // --- fix-auth ---
		httpx.WriteProblem(w, httpx.NewProblem(http.StatusForbidden, CodeSetupHost,
			"complete the setup at the server's IP address (for example http://192.0.2.10/setup), at localhost, "+
				"or at the host of server.public_url"))
		return
	}
	var in setupRequest
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := required(map[string]*string{"code": in.Code, "email": in.Email, "password": in.Password}); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	u, err := h.Auth.CompleteSetup(r.Context(), auth.SetupInput{Code: *in.Code, Email: *in.Email, Password: *in.Password,
		Name: in.Name, Timezone: in.Timezone, MapTiles: in.MapTiles}, httpx.Source(r))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if h.Reload != nil {
		if err := h.Reload(r.Context()); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	if _, err := h.startSession(w, r, u); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, me(u))
}

type loginRequest struct {
	Email    *string `json:"email"`
	Password *string `json:"password"`
}

func (h *Handlers) login(w http.ResponseWriter, r *http.Request) {
	var in loginRequest
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := required(map[string]*string{"email": in.Email, "password": in.Password}); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	u, err := h.Auth.Login(r.Context(), *in.Email, *in.Password, httpx.Source(r))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	sess, err := h.startSession(w, r, u)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, sessionOf(sess, u))
}

func (h *Handlers) session(w http.ResponseWriter, r *http.Request) {
	p := httpx.PrincipalOf(r)
	if p.Token == "" {
		httpx.WriteError(w, r, auth.ErrNoSession)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, sessionOf(p.Session, p.User))
}

func (h *Handlers) logout(w http.ResponseWriter, r *http.Request) {
	p := httpx.PrincipalOf(r)
	if p.Token == "" {
		httpx.WriteError(w, r, auth.ErrNoSession)
		return
	}
	if err := h.Auth.EndSession(r.Context(), p.Token); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.ClearSessionCookie(w, h.Guard.Secure(r))
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) me(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, me(p.User))
}
