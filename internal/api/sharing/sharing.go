// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

// Package sharing serves public sharing of boards on /api/t1 (SPEC 4.9,
// DESIGN 11.5, 11.6): a board's visibility with its view token, the
// gallery of public boards, kiosk links and their exchange for a
// view-only session.
//
// Dependency direction: imports api/httpx, auth, core, domain.
package sharing

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/shunnag/tomoshibi/internal/api/httpx"
	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
)

// Service is the sharing service these handlers use (core.ShareService
// implements it).
type Service interface {
	Get(ctx context.Context, a domain.Actor, id int64) (core.BoardShare, error)
	SetVisibility(ctx context.Context, a domain.Actor, id int64, vis domain.Visibility) (core.BoardShare, error)
	Gallery(ctx context.Context, a domain.Actor, page int) ([]core.GalleryCard, int64, error)
	KioskLinks(ctx context.Context, a domain.Actor, board int64) ([]domain.KioskLink, error)
	CreateKioskLink(ctx context.Context, a domain.Actor, board int64, label string, expires *time.Time) (domain.KioskLink, string, string, error)
	RevokeKioskLink(ctx context.Context, a domain.Actor, id int64) error
}

// Sessions starts kiosk sessions (auth.Service implements it).
type Sessions interface {
	ExchangeKioskToken(ctx context.Context, token, source string) (string, domain.Session, error)
	EndSession(ctx context.Context, token string) error
	AbsoluteExpiry(sess domain.Session) time.Time
	Now() time.Time
}

// Handlers serves the sharing endpoints. Board sharing and kiosk links
// need the board's owner or an administrator; the gallery and the kiosk
// exchange are open to anonymous callers.
type Handlers struct {
	Shares   Service
	Sessions Sessions
	Guard    httpx.Guard
}

// Register adds the routes to r.
func (h *Handlers) Register(r *httpx.Router) {
	r.Handle("GET", "/boards/{id}/share", h.share)
	r.Handle("PUT", "/boards/{id}/share", h.putShare)
	r.Handle("GET", "/gallery", h.gallery)
	r.Handle("GET", "/boards/{id}/kiosk-links", h.kioskLinks)
	r.Handle("POST", "/boards/{id}/kiosk-links", h.createKioskLink)
	r.Handle("DELETE", "/kiosk-links/{id}", h.revokeKioskLink)
	r.Handle("POST", "/kiosk/{token}/session", h.exchange)
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, core.ErrNotFound
	}
	return id, nil
}

// withID checks the session and reads {id}.
func withID(w http.ResponseWriter, r *http.Request) (domain.Actor, int64, bool) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return domain.Actor{}, 0, false
	}
	id, err := pathID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return domain.Actor{}, 0, false
	}
	return p.Actor, id, true
}

// shareJSON is components/schemas/BoardShare.
type shareJSON struct {
	Board      int64   `json:"board"`
	Visibility string  `json:"visibility"`
	ViewToken  *string `json:"viewToken"`
	Anonymous  bool    `json:"anonymous"`
	Listed     bool    `json:"listed"`
}

func shareOf(s core.BoardShare) shareJSON {
	j := shareJSON{Board: s.Board.ID, Visibility: string(s.Board.Visibility), Anonymous: s.Anonymous, Listed: s.Listed}
	if s.Board.Visibility == domain.VisibilityPublic && s.Board.ViewToken != "" {
		t := s.Board.ViewToken
		j.ViewToken = &t
	}
	return j
}

func (h *Handlers) share(w http.ResponseWriter, r *http.Request) {
	a, id, ok := withID(w, r)
	if !ok {
		return
	}
	s, err := h.Shares.Get(r.Context(), a, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, shareOf(s))
}

func (h *Handlers) putShare(w http.ResponseWriter, r *http.Request) {
	a, id, ok := withID(w, r)
	if !ok {
		return
	}
	var in struct {
		Visibility *string `json:"visibility"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Visibility == nil {
		httpx.WriteError(w, r, domain.Invalid("visibility", "required", "required"))
		return
	}
	s, err := h.Shares.SetVisibility(r.Context(), a, id, domain.Visibility(*in.Visibility))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, shareOf(s))
}

// galleryJSON is components/schemas/GalleryPage.
type galleryJSON struct {
	Page    int        `json:"page"`
	PerPage int        `json:"perPage"`
	Total   int64      `json:"total"`
	Boards  []cardJSON `json:"boards"`
}

type cardJSON struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Excerpt   string `json:"excerpt"`
	OwnerName string `json:"ownerName"`
	Photo     string `json:"photo,omitempty"`
	Score     int64  `json:"score"`
}

func (h *Handlers) gallery(w http.ResponseWriter, r *http.Request) {
	page := 1
	if s := r.URL.Query().Get("page"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			httpx.WriteError(w, r, domain.Invalid("page", "invalid", "a page number of at least 1"))
			return
		}
		page = n
	}
	cards, total, err := h.Shares.Gallery(r.Context(), httpx.PrincipalOf(r).Actor, page)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := galleryJSON{Page: page, PerPage: core.GalleryPerPage, Total: total, Boards: make([]cardJSON, 0, len(cards))}
	for _, c := range cards {
		out.Boards = append(out.Boards, cardJSON{ID: c.Board.ID, Name: c.Board.Name, Excerpt: c.Excerpt,
			OwnerName: c.OwnerName, Photo: c.Photo, Score: c.Board.Score})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// kioskJSON is components/schemas/KioskLink.
type kioskJSON struct {
	ID      int64   `json:"id"`
	Board   int64   `json:"board"`
	Label   string  `json:"label"`
	Created string  `json:"created"`
	Expires *string `json:"expires"`
	Revoked *string `json:"revoked"`
}

func timePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := httpx.Time(*t)
	return &s
}

func kioskOf(k domain.KioskLink) kioskJSON {
	return kioskJSON{ID: k.ID, Board: k.BoardID, Label: k.Label, Created: httpx.Time(k.Created),
		Expires: timePtr(k.Expires), Revoked: timePtr(k.RevokedAt)}
}

func (h *Handlers) kioskLinks(w http.ResponseWriter, r *http.Request) {
	a, id, ok := withID(w, r)
	if !ok {
		return
	}
	links, err := h.Shares.KioskLinks(r.Context(), a, id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]kioskJSON, 0, len(links))
	for _, k := range links {
		out = append(out, kioskOf(k))
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) createKioskLink(w http.ResponseWriter, r *http.Request) {
	a, id, ok := withID(w, r)
	if !ok {
		return
	}
	var in struct {
		Label   string                 `json:"label"`
		Expires httpx.Optional[string] `json:"expires"`
	}
	if _, err := httpx.DecodeOptionalJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var expires *time.Time
	if in.Expires.Set && !in.Expires.Null {
		t, err := time.Parse(time.RFC3339Nano, in.Expires.Value)
		if err != nil {
			httpx.WriteError(w, r, domain.Invalid("expires", "invalid", "an RFC 3339 date-time"))
			return
		}
		expires = &t
	}
	k, _, url, err := h.Shares.CreateKioskLink(r.Context(), a, id, in.Label, expires)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, struct {
		Link kioskJSON `json:"link"`
		URL  string    `json:"url"`
	}{kioskOf(k), url})
}

func (h *Handlers) revokeKioskLink(w http.ResponseWriter, r *http.Request) {
	a, id, ok := withID(w, r)
	if !ok {
		return
	}
	if err := h.Shares.RevokeKioskLink(r.Context(), a, id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// exchange turns a kiosk-link token into a view-only session bound to the
// link's board (DESIGN 11.5). The browser's previous session ends
// (rotation, as at login).
func (h *Handlers) exchange(w http.ResponseWriter, r *http.Request) {
	token, sess, err := h.Sessions.ExchangeKioskToken(r.Context(), r.PathValue("token"), httpx.Source(r))
	if err != nil {
		var throttled *auth.ThrottledError
		if errors.Is(err, auth.ErrNoKioskLink) || errors.As(err, &throttled) {
			httpx.WriteError(w, r, err)
			return
		}
		// httpx.Error would log the path, which carries the token.
		slog.Error("kiosk link exchange failed", "err", err)
		httpx.WriteProblem(w, httpx.NewProblem(http.StatusInternalServerError, httpx.CodeInternal, ""))
		return
	}
	if old := httpx.SessionToken(r, h.Guard.Secure(r)); old != "" {
		_ = h.Sessions.EndSession(r.Context(), old)
	}
	httpx.SetSessionCookie(w, token, h.Sessions.Now(), h.Sessions.AbsoluteExpiry(sess), h.Guard.Secure(r))
	httpx.WriteJSON(w, http.StatusOK, struct {
		User    *struct{} `json:"user"`
		Kind    string    `json:"kind"`
		Board   int64     `json:"board"`
		Expires string    `json:"expires"`
	}{nil, string(sess.Kind), sess.BoardID, httpx.Time(sess.Expires)})
}
