// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package account

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/shunnag/tomoshibi/internal/api/httpx"
	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/mailer"
)

// Account flows of DESIGN 10.2 (group Account) and 11.2. Answers to
// anonymous callers never carry a link (S-05; a link shown to whoever asks
// would hand over the account): without e-mail, administrators make reset
// and invitation links instead.

// canMail reports whether links can be mailed: SMTP is configured and the
// canonical origin (server.public_url) is set. Mailed links are never
// built from the Host header.
func (h *Handlers) canMail() bool {
	return h.Mailer != nil && h.Mailer.Configured() && h.Guard.PublicURL != nil && h.Guard.PublicURL.Host != ""
}

// smtpConfigured reports whether e-mail can be sent at all (Meta.smtp).
func (h *Handlers) smtpConfigured(s config.Snapshot) bool {
	if h.Mailer == nil {
		return s.String(config.KeySMTPHost) != ""
	}
	return h.Mailer.Configured()
}

// mailLink returns the absolute URL of an SPA path below server.public_url.
func (h *Handlers) mailLink(path string) string {
	u := h.Guard.PublicURL
	return u.Scheme + "://" + u.Host + path
}

// send mails text after the answer, so that neither the time taken nor a
// delivery failure tells whether an address is registered (S-05); a
// failure is logged.
func (h *Handlers) send(ctx context.Context, to, subject, text string) {
	ctx = context.WithoutCancel(ctx)
	go func() {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if err := h.Mailer.Send(ctx, mailer.Message{To: []string{to}, Subject: subject, Text: text}); err != nil {
			h.log().Warn("account e-mail not sent", "subject", subject, "err", err)
		}
	}()
}

// requireAll reports every member that is missing (sorted by name).
func requireAll(members map[string]*string) error {
	names := make([]string, 0, len(members))
	for name, v := range members {
		if v == nil {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var bad []domain.FieldError
	for _, name := range names {
		bad = append(bad, domain.FieldError{Field: name, Code: "required", Message: "required"})
	}
	if len(bad) > 0 {
		return &domain.InvalidError{Fields: bad}
	}
	return nil
}

type acceptedJSON struct {
	Status string `json:"status"`
}

var accepted = acceptedJSON{Status: "accepted"}

func linkGone(w http.ResponseWriter) {
	httpx.WriteProblem(w, httpx.NewProblem(http.StatusNotFound, httpx.CodeNotFound, "the link is not valid or has expired"))
}

func forbidden(w http.ResponseWriter, detail string) {
	httpx.WriteProblem(w, httpx.NewProblem(http.StatusForbidden, httpx.CodeForbidden, detail))
}

type signupRequest struct {
	Email *string `json:"email"`
	// Password is accepted from older clients and ignored: the password
	// is chosen at activation.
	Password *string `json:"password"`
}

// signup creates a pending account and mails its activation link; only
// with auth.signup = open and e-mail available. The answer is the same
// whether or not the address is registered. No password is kept from
// this unauthenticated request (the link holder chooses it at
// activation).
func (h *Handlers) signup(w http.ResponseWriter, r *http.Request) {
	var in signupRequest
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := requireAll(map[string]*string{"email": in.Email}); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s := h.Settings.Settings()
	if s.String(config.KeyAuthSignup) != "open" {
		forbidden(w, "sign-up is closed on this instance: ask an administrator for an account or an invitation")
		return
	}
	if !h.canMail() {
		forbidden(w, "sign-up needs e-mail (SMTP and server.public_url); ask an administrator for an account")
		return
	}
	is, err := h.Auth.Signup(r.Context(), *in.Email, s.String(config.KeyInstanceDefaultLocale), httpx.Source(r))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if is.Token != "" {
		name := s.String(config.KeyInstanceName)
		link := h.mailLink("/activate?t=" + url.QueryEscape(is.Token))
		exp := is.Expires.UTC().Format("2006-01-02 15:04 UTC")
		h.send(r.Context(), strings.TrimSpace(*in.Email), fmt.Sprintf("%s: アカウントの有効化 / Activate your account", name),
			fmt.Sprintf("%s へのご登録ありがとうございます。次のリンクを開いてパスワードを決めると、アカウントが使えるようになります（%s まで有効）。\n%s\n\n"+
				"Thank you for signing up to %s. Open the link below and choose a password to activate your account (valid until %s).\n%s\n\n"+
				"心当たりがない場合は、このメールを無視してください。 / If you did not sign up, ignore this e-mail.\n",
				name, exp, link, name, exp, link))
	}
	httpx.WriteJSON(w, http.StatusAccepted, accepted)
}

type activateRequest struct {
	Token    *string `json:"token"`
	Password *string `json:"password"`
}

// activate uses an activation link with the password the link holder
// chooses, and logs the account in.
func (h *Handlers) activate(w http.ResponseWriter, r *http.Request) {
	var in activateRequest
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := requireAll(map[string]*string{"token": in.Token, "password": in.Password}); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	u, err := h.Auth.Activate(r.Context(), *in.Token, *in.Password, httpx.Source(r))
	if errors.Is(err, auth.ErrLinkInvalid) {
		linkGone(w)
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if _, err := h.startSession(w, r, u); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, me(u))
}

type forgotRequest struct {
	Email *string `json:"email"`
}

// forgot mails a reset link when e-mail is available. The answer is the
// same for known and unknown addresses, and never contains a link.
func (h *Handlers) forgot(w http.ResponseWriter, r *http.Request) {
	var in forgotRequest
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := requireAll(map[string]*string{"email": in.Email}); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !h.canMail() {
		if !auth.ValidEmail(strings.TrimSpace(*in.Email)) {
			httpx.WriteError(w, r, domain.Invalid("email", "invalid", "not an e-mail address"))
			return
		}
		httpx.WriteJSON(w, http.StatusAccepted, accepted)
		return
	}
	is, u, err := h.Auth.RequestReset(r.Context(), *in.Email, httpx.Source(r))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if is.Token != "" {
		name := h.Settings.Settings().String(config.KeyInstanceName)
		link := h.mailLink("/password/reset?t=" + url.QueryEscape(is.Token))
		exp := is.Expires.UTC().Format("2006-01-02 15:04 UTC")
		h.send(r.Context(), u.Email, fmt.Sprintf("%s: パスワードの再設定 / Password reset", name),
			fmt.Sprintf("次のリンクを開いて、新しいパスワードを決めてください（%s まで有効）。\n%s\n\n"+
				"Open the link below to choose a new password (valid until %s).\n%s\n\n"+
				"心当たりがない場合は、このメールを無視してください。パスワードは変わりません。 / If you did not ask for this, ignore this e-mail; your password stays the same.\n",
				exp, link, exp, link))
	}
	httpx.WriteJSON(w, http.StatusAccepted, accepted)
}

type resetRequest struct {
	Token    *string `json:"token"`
	Password *string `json:"password"`
}

// reset sets a new password with a reset link; every session of the user
// ends.
func (h *Handlers) reset(w http.ResponseWriter, r *http.Request) {
	var in resetRequest
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := requireAll(map[string]*string{"token": in.Token, "password": in.Password}); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	u, err := h.Auth.ResetPassword(r.Context(), *in.Token, *in.Password, httpx.Source(r))
	if errors.Is(err, auth.ErrLinkInvalid) {
		linkGone(w)
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log().Info("password reset with a link", "user", u.ID)
	w.WriteHeader(http.StatusNoContent)
}

type inviteAcceptRequest struct {
	Token    *string `json:"token"`
	Password *string `json:"password"`
	Name     string  `json:"name"`
}

// acceptInvite creates the invited account and logs it in.
func (h *Handlers) acceptInvite(w http.ResponseWriter, r *http.Request) {
	var in inviteAcceptRequest
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := requireAll(map[string]*string{"token": in.Token, "password": in.Password}); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	u, err := h.Auth.AcceptInvite(r.Context(), *in.Token, *in.Password, in.Name,
		h.Settings.Settings().String(config.KeyInstanceDefaultLocale), httpx.Source(r))
	switch {
	case errors.Is(err, auth.ErrLinkInvalid):
		linkGone(w)
		return
	case errors.Is(err, auth.ErrEmailTaken):
		httpx.WriteProblem(w, httpx.NewProblem(http.StatusConflict, httpx.CodeConflict, "an account with this e-mail address exists"))
		return
	case err != nil:
		httpx.WriteError(w, r, err)
		return
	}
	if _, err := h.startSession(w, r, u); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log().Info("invitation accepted", "user", u.ID, "role", u.Role)
	httpx.WriteJSON(w, http.StatusCreated, me(u))
}

type mePatchRequest struct {
	Name   *string `json:"name"`
	Locale *string `json:"locale"`
}

func (h *Handlers) patchMe(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	var in mePatchRequest
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	u, err := h.Auth.UpdateProfile(r.Context(), p.User.ID, in.Name, in.Locale)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, me(u))
}

type passwordChangeRequest struct {
	Current  *string `json:"current"`
	Password *string `json:"password"`
}

// changePassword replaces the password after confirming the current one;
// the user's other sessions end, this one stays.
func (h *Handlers) changePassword(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	var in passwordChangeRequest
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := requireAll(map[string]*string{"current": in.Current, "password": in.Password}); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	err := h.Auth.ChangePassword(r.Context(), p.User, *in.Current, *in.Password, auth.HashToken(p.Token))
	if errors.Is(err, auth.ErrWrongPassword) {
		forbidden(w, "the current password is wrong")
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log().Info("password changed", "user", p.User.ID)
	w.WriteHeader(http.StatusNoContent)
}

type userKeyJSON struct {
	UserKey string `json:"userKey"`
}

// userKey reveals the user key (logged without the key, S-10).
func (h *Handlers) userKey(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	if p.User.UserKey == "" {
		httpx.WriteProblem(w, httpx.NewProblem(http.StatusNotFound, httpx.CodeNotFound, "no user key yet: generate one"))
		return
	}
	h.log().Info("user key revealed", "user", p.User.ID)
	httpx.WriteJSON(w, http.StatusOK, userKeyJSON{UserKey: p.User.UserKey})
}

// regenerateUserKey generates the first or a new user key.
func (h *Handlers) regenerateUserKey(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	key, err := h.Auth.RegenerateUserKey(r.Context(), p.User.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.log().Info("user key generated", "user", p.User.ID, "replaced", p.User.UserKey != "")
	httpx.WriteJSON(w, http.StatusOK, userKeyJSON{UserKey: key})
}

// sessionInfoJSON is components/schemas/SessionInfo.
type sessionInfoJSON struct {
	ID        string `json:"id"`
	Current   bool   `json:"current"`
	Created   string `json:"created"`
	LastSeen  string `json:"lastSeen"`
	IP        string `json:"ip,omitempty"`
	UserAgent string `json:"userAgent,omitempty"`
}

func (h *Handlers) listSessions(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	list, err := h.Auth.Sessions(r.Context(), p.User.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	current := auth.HashToken(p.Token)
	out := make([]sessionInfoJSON, 0, len(list))
	for _, s := range list {
		out = append(out, sessionInfoJSON{ID: auth.SessionID(s.IDHash), Current: bytes.Equal(s.IDHash, current),
			Created: httpx.Time(s.Created), LastSeen: httpx.Time(s.LastSeen), IP: s.IP, UserAgent: s.UA})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) revokeSession(w http.ResponseWriter, r *http.Request) {
	p, ok := httpx.RequireUser(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if err := h.Auth.RevokeSession(r.Context(), p.User.ID, id); err != nil {
		httpx.WriteError(w, r, err) // store.ErrNotFound: 404, also for another user's session
		return
	}
	if id == auth.SessionID(auth.HashToken(p.Token)) {
		httpx.ClearSessionCookie(w, h.Guard.Secure(r))
	}
	w.WriteHeader(http.StatusNoContent)
}
