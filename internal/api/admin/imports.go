// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package admin

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/shunnag/tomoshibi/internal/api/httpx"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/importer"
	"github.com/shunnag/tomoshibi/internal/store"
)

// manifestItem is one element of ChannelManifest.channels.
type manifestItem struct {
	ID         int64    `json:"id"`
	Owner      string   `json:"owner"`
	WriteKey   string   `json:"writeKey"`
	ReadKey    string   `json:"readKey"`
	Name       string   `json:"name"`
	Fields     []string `json:"fields"`
	DeviceKeys []string `json:"deviceKeys"`
	UserKey    string   `json:"userKey"`
}

// manifestRequest is components/schemas/ChannelManifest: channels as JSON
// objects, or the text of a manifest file in the command line's format
// (CSV with a header row or a JSON array; DESIGN 14.1).
type manifestRequest struct {
	Channels []manifestItem `json:"channels"`
	Manifest *string        `json:"manifest"`
}

// reportItem is one member of ImportReport.items.
type reportItem struct {
	Kind     string   `json:"kind"`
	ID       int64    `json:"id"`
	Result   string   `json:"result"`
	Message  string   `json:"message,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

type reportJSON struct {
	Items []reportItem `json:"items"`
}

// importChannels imports channels with chosen ids and keys (SPEC 2.11,
// C-34). Each channel is imported on its own: a conflicting or invalid
// one is rejected with the reason and the others are created; nothing is
// renumbered. A missing owner is created as an active account without a
// password (the administrator then hands over a reset link).
func (h *Handlers) importChannels(w http.ResponseWriter, r *http.Request, p httpx.Principal) {
	var in manifestRequest
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	lang := p.User.Locale
	var specs []importer.ChannelSpec
	userKeys := map[int]string{}
	switch {
	case in.Manifest != nil && len(in.Channels) > 0:
		httpx.WriteError(w, r, domain.Invalid("manifest", "invalid", "send either channels or manifest"))
		return
	case in.Manifest != nil:
		var errs []error
		specs, errs = importer.ReadManifest(strings.NewReader(*in.Manifest))
		if len(errs) > 0 {
			var bad []domain.FieldError
			for _, err := range errs {
				msg := err.Error()
				var pr *importer.Problem
				if errors.As(err, &pr) {
					msg = pr.Text(lang)
				}
				bad = append(bad, domain.FieldError{Field: "manifest", Code: "invalid", Message: msg})
			}
			httpx.WriteError(w, r, &domain.InvalidError{Fields: bad})
			return
		}
	case len(in.Channels) > 0:
		for i, c := range in.Channels {
			if len(c.Fields) > 8 {
				httpx.WriteError(w, r, domain.Invalid("channels.fields", "too_long", "at most 8 field names"))
				return
			}
			s := importer.ChannelSpec{At: importer.NewProblem("%d 番目のチャネル", "channel %d", i+1), ID: c.ID,
				Owner: strings.TrimSpace(c.Owner), WriteKey: strings.TrimSpace(c.WriteKey), ReadKey: strings.TrimSpace(c.ReadKey),
				Name: c.Name}
			copy(s.Fields[:], c.Fields)
			for _, k := range c.DeviceKeys {
				s.DevKeys = append(s.DevKeys, strings.TrimSpace(k))
			}
			if c.UserKey != "" {
				userKeys[i] = c.UserKey
			}
			specs = append(specs, s)
		}
	default:
		httpx.WriteError(w, r, domain.Invalid("channels", "required", "list at least one channel"))
		return
	}

	ctx := r.Context()
	now := h.Clock.Now().UTC()
	settings := h.Settings.Settings()
	out := reportJSON{Items: []reportItem{}}
	for i, s := range specs {
		item := reportItem{Kind: "channel", ID: s.ID, Result: "rejected"}
		reject := func(msgs ...string) {
			item.Message = strings.Join(msgs, " / ")
			out.Items = append(out.Items, item)
		}
		if s.ID < 1 || s.ID > importer.MaxChannelID {
			// Without a valid id the item cannot be reported by id.
			httpx.WriteError(w, r, domain.Invalid("channels.id", "invalid", "a channel id from 1 to 2147483647"))
			return
		}
		if s.Owner == "" || importer.CheckEmail(s.Owner) != nil {
			reject(importer.Locate(s.At, importer.NewProblem("持ち主（owner）のメールアドレスが正しくありません。",
				"the owner's e-mail address is missing or not valid")).Text(lang))
			continue
		}
		owner, created, err := h.ensureOwner(r, s.Owner)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		// An owner made for an item that is then rejected is removed again.
		undoOwner := func() {
			if created {
				if err := h.Store.Users().Delete(context.WithoutCancel(ctx), owner.ID); err != nil {
					h.Log.Warn("owner created for a rejected import item not removed", "user", owner.ID, "err", err)
				}
			}
		}
		// One planner per item: the items are imported independently, and
		// ids or device keys taken by an earlier item are conflicts in the
		// store.
		pc, warnings, errs := importer.NewPlanner(h.Store, settings, now).Plan(ctx, s)
		if len(errs) > 0 {
			var msgs []string
			for _, e := range errs {
				var pr *importer.Problem
				if errors.As(e, &pr) {
					msgs = append(msgs, pr.Text(lang))
					continue
				}
				undoOwner()
				httpx.WriteError(w, r, e)
				return
			}
			undoOwner()
			reject(msgs...)
			continue
		}
		for _, wn := range warnings {
			item.Warnings = append(item.Warnings, wn.Text(lang))
		}
		c, _, err := h.Store.Channels().Create(ctx, pc.Create)
		if errors.Is(err, store.ErrConflict) {
			undoOwner()
			reject(importer.Locate(s.At, importer.NewProblem("チャネル番号 %d かデバイスキーが、すでに使われています。番号は変えずに取り込むので、この項目は取り込みませんでした。",
				"channel id %d or a device key is already in use; imports keep their ids, so this item was not imported", s.ID)).Text(lang))
			continue
		}
		if err != nil {
			undoOwner()
			httpx.WriteError(w, r, err)
			return
		}
		if created {
			out.Items = append(out.Items, reportItem{Kind: "user", ID: owner.ID, Result: "created",
				Message: importer.NewProblem("%s を作りました。パスワードはまだないので、ユーザー一覧からパスワード再設定のリンクを作って渡してください。",
					"%s was created without a password: make a password-reset link on the users page and hand it over", owner.Email).Text(lang)})
		}
		if k, ok := userKeys[i]; ok {
			if wn := h.importUserKey(r, owner, k, s.ID); wn != nil {
				item.Warnings = append(item.Warnings, importer.Locate(s.At, wn).Text(lang))
			}
		}
		item.Result = "created"
		if pc.GenRead {
			item.Message = importer.NewProblem("リードキーは新しく作りました。", "a new read key was generated").Text(lang)
		}
		out.Items = append(out.Items, item)
		h.Log.Info("admin imported a channel", "channel", c.ID, "owner", c.UserID, "user", p.User.ID)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// ensureOwner returns the user of email, creating an active account
// without a password when there is none.
func (h *Handlers) ensureOwner(r *http.Request, email string) (domain.User, bool, error) {
	u, err := h.Store.Users().ByEmail(r.Context(), email)
	if err == nil {
		return u, false, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return u, false, err
	}
	u, err = h.Store.Users().Create(r.Context(), store.UserCreate{Email: email, Role: domain.RoleMember, State: domain.UserActive,
		Locale: h.Settings.Settings().String("instance.default_locale"), Now: h.Clock.Now().UTC()})
	if errors.Is(err, store.ErrConflict) { // created meanwhile
		u, err = h.Store.Users().ByEmail(r.Context(), email)
		return u, false, err
	}
	if err == nil {
		h.Log.Info("admin import created a user", "user", u.ID)
	}
	return u, err == nil, err
}

// importUserKey gives the owner the imported user key when the owner has
// none; otherwise, or when the key is invalid or taken, it returns a
// warning and changes nothing.
func (h *Handlers) importUserKey(r *http.Request, owner domain.User, key string, ch int64) *importer.Problem {
	if p := importer.CheckUserKey(key); p != nil {
		return p
	}
	if owner.UserKey == key {
		return importer.UserKeyWarning(key, ch)
	}
	if owner.UserKey != "" {
		return importer.NewProblem("持ち主にはすでに別のユーザーキーがあるため、指定のユーザーキーは取り込みませんでした。",
			"the owner already has another user key, so the given user key was not imported")
	}
	if _, err := h.Store.Users().Update(r.Context(), owner.ID, store.UserPatch{UserKey: &key}); errors.Is(err, store.ErrConflict) {
		return importer.NewProblem("ユーザーキーを取り込めませんでした（ほかのユーザーが使っています）。",
			"the user key could not be imported (another user has it)")
	} else if err != nil {
		h.Log.Warn("user key not imported", "user", owner.ID, "err", err)
		return importer.NewProblem("ユーザーキーを取り込めませんでした。", "the user key could not be imported")
	}
	return importer.UserKeyWarning(key, ch)
}
