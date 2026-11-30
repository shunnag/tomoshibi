// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/shunnag/tomoshibi/internal/api/httpx"
	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/importer"
	"github.com/shunnag/tomoshibi/internal/mailer"
	"github.com/shunnag/tomoshibi/internal/store"
)

// perPage is the page size of the user list.
const perPage = 50

type quotasJSON struct {
	MaxCh  *int64 `json:"maxCh"`
	MaxBd  *int64 `json:"maxBd"`
	MaxNtf *int64 `json:"maxNtf"`
}

// userJSON is components/schemas/AdminUser. It never carries the user key
// itself (S-10).
type userJSON struct {
	ID          int64      `json:"id"`
	Email       string     `json:"email"`
	Name        string     `json:"name"`
	Role        string     `json:"role"`
	State       string     `json:"state"`
	Channels    int64      `json:"channels"`
	HasUserKey  bool       `json:"hasUserKey"`
	HasPassword bool       `json:"hasPassword"`
	Paid        bool       `json:"paid"`
	Quotas      quotasJSON `json:"quotas"`
	Created     string     `json:"created"`
	LastLogin   *string    `json:"lastLogin"`
}

func (h *Handlers) userOf(ctx context.Context, u domain.User) (userJSON, error) {
	n, err := h.Store.Channels().CountByUser(ctx, u.ID)
	if err != nil {
		return userJSON{}, err
	}
	out := userJSON{ID: u.ID, Email: u.Email, Name: u.Name, Role: string(u.Role), State: string(u.State), Channels: n,
		HasUserKey: u.UserKey != "", HasPassword: u.PasswordHash != "", Paid: u.Paid,
		Quotas:  quotasJSON{MaxCh: u.MaxCh, MaxBd: u.MaxBd, MaxNtf: u.MaxNtf},
		Created: httpx.Time(u.Created)}
	if u.LastLogin != nil {
		t := httpx.Time(*u.LastLogin)
		out.LastLogin = &t
	}
	return out, nil
}

type userPageJSON struct {
	Page    int        `json:"page"`
	PerPage int        `json:"perPage"`
	Total   int64      `json:"total"`
	Users   []userJSON `json:"users"`
}

func queryPage(r *http.Request) (int, error) {
	v := r.URL.Query().Get("page")
	if v == "" {
		return 1, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 1_000_000 {
		return 0, domain.Invalid("page", "invalid", "a page number from 1")
	}
	return n, nil
}

func (h *Handlers) listUsers(w http.ResponseWriter, r *http.Request, _ httpx.Principal) {
	page, err := queryPage(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) > 254 {
		httpx.WriteError(w, r, domain.Invalid("q", "too_long", "at most 254 bytes"))
		return
	}
	users, total, err := h.Store.Users().List(r.Context(), store.UserQuery{Search: q, Page: store.Page{Page: page, PerPage: perPage}})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := userPageJSON{Page: page, PerPage: perPage, Total: total, Users: make([]userJSON, 0, len(users))}
	for _, u := range users {
		j, err := h.userOf(r.Context(), u)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		out.Users = append(out.Users, j)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

type createUserRequest struct {
	ID       int64       `json:"id"`
	Email    *string     `json:"email"`
	Name     string      `json:"name"`
	Password string      `json:"password"`
	Role     domain.Role `json:"role"`
	UserKey  string      `json:"userKey"`
}

// createUser adds an active account. Without a password the account
// cannot log in until the administrator hands over a reset link.
func (h *Handlers) createUser(w http.ResponseWriter, r *http.Request, _ httpx.Principal) {
	var in createUserRequest
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var bad []domain.FieldError
	email := ""
	if in.Email != nil {
		email = strings.TrimSpace(*in.Email)
	}
	if !auth.ValidEmail(email) {
		bad = append(bad, domain.FieldError{Field: "email", Code: "invalid", Message: "not an e-mail address"})
	}
	name := strings.TrimSpace(in.Name)
	if !auth.ValidName(name) {
		bad = append(bad, domain.FieldError{Field: "name", Code: "too_long", Message: "at most 32 characters"})
	}
	if in.Role == "" {
		in.Role = domain.RoleMember
	}
	if !auth.ValidRole(in.Role) {
		bad = append(bad, domain.FieldError{Field: "role", Code: "invalid", Message: "admin, member or viewer"})
	}
	if in.ID < 0 || in.ID > importer.MaxChannelID {
		bad = append(bad, domain.FieldError{Field: "id", Code: "invalid", Message: "a positive id below 2^31"})
	}
	if in.UserKey != "" && importer.CheckUserKey(in.UserKey) != nil {
		bad = append(bad, domain.FieldError{Field: "userKey", Code: "invalid", Message: "8 to 48 characters of A-Z a-z 0-9 _ -"})
	}
	if in.Password != "" {
		var inv *domain.InvalidError
		if err := h.Auth.ValidatePassword(in.Password, email); errors.As(err, &inv) {
			bad = append(bad, inv.Fields...)
		}
	}
	if len(bad) > 0 {
		httpx.WriteError(w, r, &domain.InvalidError{Fields: bad})
		return
	}
	hash := ""
	if in.Password != "" {
		var err error
		if hash, err = h.Auth.HashPassword(r.Context(), in.Password); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	u, err := h.Store.Users().Create(r.Context(), store.UserCreate{ID: in.ID, Email: email, Name: name, PasswordHash: hash,
		Role: in.Role, State: domain.UserActive, UserKey: in.UserKey, Locale: h.Settings.Settings().String("instance.default_locale"),
		Now: h.Clock.Now().UTC()})
	if errors.Is(err, store.ErrConflict) {
		conflict(w, "the e-mail address, the user key or the id is already in use")
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	j, err := h.userOf(r.Context(), u)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.Log.Info("admin created a user", "user", u.ID, "role", u.Role)
	w.Header().Set("Location", fmt.Sprintf("/api/t1/admin/users/%d", u.ID))
	httpx.WriteJSON(w, http.StatusCreated, j)
}

type quotasPatch struct {
	MaxCh  httpx.Optional[int64] `json:"maxCh"`
	MaxBd  httpx.Optional[int64] `json:"maxBd"`
	MaxNtf httpx.Optional[int64] `json:"maxNtf"`
}

type patchUserRequest struct {
	Name    *string           `json:"name"`
	Role    *domain.Role      `json:"role"`
	State   *domain.UserState `json:"state"`
	UserKey *string           `json:"userKey"`
	Quotas  *quotasPatch      `json:"quotas"`
}

// lastAdmin reports whether u is the only active administrator.
func (h *Handlers) lastAdmin(ctx context.Context, u domain.User) (bool, error) {
	if u.Role != domain.RoleAdmin || u.State != domain.UserActive {
		return false, nil
	}
	users, _, err := h.Store.Users().List(ctx, store.UserQuery{})
	if err != nil {
		return false, err
	}
	for _, x := range users {
		if x.ID != u.ID && x.Role == domain.RoleAdmin && x.State == domain.UserActive {
			return false, nil
		}
	}
	return true, nil
}

func quota(field string, o httpx.Optional[int64], bad *[]domain.FieldError) *int64 {
	if !o.Set {
		return nil
	}
	if o.Null {
		v := int64(-1) // instance default
		return &v
	}
	if o.Value < 0 {
		*bad = append(*bad, domain.FieldError{Field: "quotas." + field, Code: "invalid", Message: "0 (unlimited) or more"})
		return nil
	}
	v := o.Value
	return &v
}

func (h *Handlers) patchUser(w http.ResponseWriter, r *http.Request, _ httpx.Principal) {
	id, err := pathID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in patchUserRequest
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	u, err := h.Store.Users().Get(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var p store.UserPatch
	var bad []domain.FieldError
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if !auth.ValidName(n) {
			bad = append(bad, domain.FieldError{Field: "name", Code: "too_long", Message: "at most 32 characters"})
		}
		p.Name = &n
	}
	if in.Role != nil {
		if !auth.ValidRole(*in.Role) {
			bad = append(bad, domain.FieldError{Field: "role", Code: "invalid", Message: "admin, member or viewer"})
		}
		p.Role = in.Role
	}
	if in.State != nil {
		if *in.State != domain.UserActive && *in.State != domain.UserDisabled {
			bad = append(bad, domain.FieldError{Field: "state", Code: "invalid", Message: "active or disabled"})
		}
		p.State = in.State
	}
	if in.UserKey != nil {
		if *in.UserKey != "" && importer.CheckUserKey(*in.UserKey) != nil {
			bad = append(bad, domain.FieldError{Field: "userKey", Code: "invalid", Message: "8 to 48 characters of A-Z a-z 0-9 _ -"})
		}
		p.UserKey = in.UserKey
	}
	if in.Quotas != nil {
		p.MaxCh = quota("maxCh", in.Quotas.MaxCh, &bad)
		p.MaxBd = quota("maxBd", in.Quotas.MaxBd, &bad)
		p.MaxNtf = quota("maxNtf", in.Quotas.MaxNtf, &bad)
	}
	if len(bad) > 0 {
		httpx.WriteError(w, r, &domain.InvalidError{Fields: bad})
		return
	}
	demote := p.Role != nil && *p.Role != domain.RoleAdmin || p.State != nil && *p.State != domain.UserActive
	if demote {
		last, err := h.lastAdmin(r.Context(), u)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if last {
			conflict(w, "the instance needs at least one active administrator")
			return
		}
	}
	u, err = h.Store.Users().Update(r.Context(), id, p)
	if errors.Is(err, store.ErrConflict) {
		conflict(w, "the user key is already in use")
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if u.State != domain.UserActive {
		if _, err := h.Store.Sessions().DeleteByUser(r.Context(), u.ID, nil); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	j, err := h.userOf(r.Context(), u)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.Log.Info("admin changed a user", "user", u.ID, "role", u.Role, "state", u.State)
	httpx.WriteJSON(w, http.StatusOK, j)
}

func (h *Handlers) deleteUser(w http.ResponseWriter, r *http.Request, p httpx.Principal) {
	id, err := pathID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	u, err := h.Store.Users().Get(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if u.ID == p.User.ID {
		conflict(w, "administrators cannot delete their own account here")
		return
	}
	last, err := h.lastAdmin(r.Context(), u)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if last {
		conflict(w, "the instance needs at least one active administrator")
		return
	}
	if err := h.Store.Users().Delete(r.Context(), id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.Log.Info("admin deleted a user and everything the user owned", "user", id)
	w.WriteHeader(http.StatusNoContent)
}

// linkJSON is components/schemas/Link.
type linkJSON struct {
	URL     string `json:"url"`
	Expires string `json:"expires"`
	Mailed  bool   `json:"mailed"`
}

func (h *Handlers) resetLink(w http.ResponseWriter, r *http.Request, _ httpx.Principal) {
	id, err := pathID(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	is, err := h.Auth.ResetLink(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.Log.Info("admin made a password-reset link", "user", id)
	httpx.WriteJSON(w, http.StatusOK, linkJSON{URL: h.linkTo(r, "/password/reset?t="+url.QueryEscape(is.Token)),
		Expires: httpx.Time(is.Expires)})
}

type inviteRequest struct {
	Email *string     `json:"email"`
	Role  domain.Role `json:"role"`
}

// invite makes an invitation link; it is mailed when e-mail with links
// can be sent and shown to the administrator in any case.
func (h *Handlers) invite(w http.ResponseWriter, r *http.Request, _ httpx.Principal) {
	var in inviteRequest
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Email == nil {
		httpx.WriteError(w, r, domain.Invalid("email", "required", "required"))
		return
	}
	is, err := h.Auth.CreateInvite(r.Context(), *in.Email, in.Role)
	if errors.Is(err, auth.ErrEmailTaken) {
		conflict(w, "an account with this e-mail address exists")
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	path := "/invite?t=" + url.QueryEscape(is.Token)
	out := linkJSON{URL: h.linkTo(r, path), Expires: httpx.Time(is.Expires)}
	if h.canMail() {
		link := h.linkTo(r, path)
		name := h.instanceName()
		exp := is.Expires.UTC().Format("2006-01-02 15:04 UTC")
		err := h.Mailer.Send(r.Context(), mailer.Message{To: []string{strings.TrimSpace(*in.Email)},
			Subject: fmt.Sprintf("%s への招待 / Invitation to %s", name, name),
			Text: fmt.Sprintf("%s に招待されました。次のリンクを開いて、パスワードを決めてください（%s まで有効）。\n%s\n\n"+
				"You have been invited to %s. Open the link below and choose a password (valid until %s).\n%s\n", name, exp, link, name, exp, link)})
		if err != nil {
			h.Log.Warn("invitation e-mail not sent; the link is shown to the administrator", "err", err)
		} else {
			out.Mailed = true
		}
	}
	h.Log.Info("admin made an invitation", "role", in.Role, "mailed", out.Mailed)
	httpx.WriteJSON(w, http.StatusCreated, out)
}
