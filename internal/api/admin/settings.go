// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/shunnag/tomoshibi/internal/api/httpx"
	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/backup"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/mailer"
)

// settingJSON is components/schemas/SettingView: one runtime setting
// (editable unless pinned) or one bootstrap value (read-only, pinned). The
// value of a secret setting is never sent; stored says whether one is set.
type settingJSON struct {
	Key     string     `json:"key"`
	Tier    string     `json:"tier"`
	Value   any        `json:"value"`
	Default any        `json:"default"`
	Kind    string     `json:"kind"`
	Enum    []string   `json:"enum,omitempty"`
	Min     *int64     `json:"min,omitempty"`
	Max     *int64     `json:"max,omitempty"`
	Scope   string     `json:"scope,omitempty"`
	Pinned  bool       `json:"pinned"`
	Secret  bool       `json:"secret,omitempty"`
	Stored  bool       `json:"stored"`
	Strict  any        `json:"strict"`
	Doc     string     `json:"doc,omitempty"`
	Spec    string     `json:"spec,omitempty"`
	Source  sourceJSON `json:"source"`
}

// sourceJSON is components/schemas/SettingSource: where a value came from.
type sourceJSON struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
	Line int    `json:"line,omitempty"`
}

func sourceOf(s config.Source) sourceJSON {
	if s.Kind == "" {
		s.Kind = config.SourceDefault
	}
	return sourceJSON{Kind: string(s.Kind), Name: s.Name, Line: s.Line}
}

func (h *Handlers) settingViews(ctx context.Context) ([]settingJSON, error) {
	rows, err := h.Store.Settings().All(ctx)
	if err != nil {
		return nil, err
	}
	stored := map[string]bool{}
	for _, r := range rows {
		stored[r.Key] = true
	}
	snap := h.Settings.Settings()
	out := make([]settingJSON, 0, len(config.Registry)+len(h.Bootstrap))
	for _, s := range config.Registry {
		v := settingJSON{Key: s.Key, Tier: "runtime", Value: snap.Value(s.Key), Default: s.Default, Kind: string(s.Kind),
			Enum: s.Enum, Min: s.Min, Max: s.Max, Scope: string(s.Scope), Secret: s.Secret, Stored: stored[s.Key],
			Strict: s.Strict, Doc: s.Doc, Spec: s.Spec, Source: sourceOf(config.Source{})}
		switch src, pinned := h.Pinned[s.Key]; {
		case pinned:
			v.Pinned, v.Source = true, sourceOf(src)
		case v.Stored:
			v.Source = sourceOf(config.Source{Kind: config.SourceDatabase})
		}
		if s.Secret {
			v.Value = ""
		}
		out = append(out, v)
	}
	for _, b := range h.Bootstrap {
		v := settingJSON{Key: b.Key, Tier: "bootstrap", Pinned: true, Stored: true, Doc: b.Doc, Source: sourceOf(b.Source)}
		switch x := b.Value.(type) {
		case bool:
			v.Kind, v.Value, v.Default = string(config.KindBool), x, x
		case int64:
			v.Kind, v.Value, v.Default = string(config.KindInt), x, x
		case []string:
			s := strings.Join(x, ", ")
			v.Kind, v.Value, v.Default = string(config.KindString), s, s
		default:
			s := fmt.Sprint(x)
			v.Kind, v.Value, v.Default = string(config.KindString), s, s
		}
		out = append(out, v)
	}
	return out, nil
}

func (h *Handlers) getSettings(w http.ResponseWriter, r *http.Request, _ httpx.Principal) {
	out, err := h.settingViews(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// readOnly reports whether key is set at start-up: a bootstrap value or a
// runtime setting pinned in tomoshibi.toml or the environment.
func (h *Handlers) readOnly(key string) bool {
	if _, ok := h.Pinned[key]; ok {
		return true
	}
	for _, b := range h.Bootstrap {
		if b.Key == key {
			return true
		}
	}
	return false
}

// change is one validated setting change; reset restores the default.
type change struct {
	key   string
	value any
	reset bool
}

// patchSettings stores runtime settings: a value is validated against the
// registry, null restores the default. Every member is checked before
// anything is written; the new values take effect at once. Bootstrap and
// pinned settings are read-only (409).
func (h *Handlers) patchSettings(w http.ResponseWriter, r *http.Request, p httpx.Principal) {
	var in map[string]any
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	keys := make([]string, 0, len(in))
	for k := range in {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var bad []domain.FieldError
	var pinned []string
	var changes []change
	next := h.Settings.Settings()
	for _, k := range keys {
		def, ok := config.Lookup(k)
		switch {
		case h.readOnly(k):
			pinned = append(pinned, k)
			continue
		case !ok:
			bad = append(bad, domain.FieldError{Field: k, Code: "unknown", Message: "not a runtime setting"})
			continue
		}
		v := in[k]
		if v == nil || def.Secret && v == "" {
			changes = append(changes, change{key: k, reset: true})
			n, _ := next.With(k, def.Default)
			next = n
			continue
		}
		n, err := next.With(k, v)
		if err != nil {
			bad = append(bad, domain.FieldError{Field: k, Code: "invalid", Message: strings.TrimPrefix(err.Error(), "config: ")})
			continue
		}
		// --- fix-auth: backup.dir stays within the data directory ---
		if k == config.KeyBackupDir && !backup.Within(h.DataDir, n.String(k)) {
			bad = append(bad, domain.FieldError{Field: k, Code: "outside_data_dir",
				Message: "a directory within the data directory (for example backups); set other places in tomoshibi.toml or " +
					config.EnvName(k)})
			continue
		}
		// --- end fix-auth ---
		// --- last-data: not a folder that other parts of the server purge ---
		if k == config.KeyBackupDir && backup.Reserved(h.DataDir, n.String(k)) {
			bad = append(bad, domain.FieldError{Field: k, Code: "reserved_dir",
				Message: "imports, acme and tls in the data directory belong to the server and are purged or replaced; choose another directory (for example backups)"})
			continue
		}
		// --- end last-data ---
		next = n
		changes = append(changes, change{key: k, value: n.Value(k)})
	}
	if len(pinned) > 0 {
		conflict(w, "read-only (set at start-up): "+strings.Join(pinned, ", "))
		return
	}
	bad = append(bad, consistency(next)...)
	if len(bad) > 0 {
		httpx.WriteError(w, r, &domain.InvalidError{Fields: bad})
		return
	}
	now := h.Clock.Now().UTC()
	for _, c := range changes {
		var err error
		if c.reset {
			err = h.Store.Settings().Delete(r.Context(), c.key)
		} else {
			err = h.storeSetting(r.Context(), c, p.User.ID, now)
		}
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	if h.Reload != nil {
		if err := h.Reload(r.Context()); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	for _, c := range changes {
		if c.key == config.KeyIDsNativeStart {
			h.Store.Maintenance().SetNativeStart(h.Settings.Settings().Int(config.KeyIDsNativeStart))
		}
		h.Log.Info("admin changed a runtime setting", "key", c.key, "reset", c.reset, "user", p.User.ID)
	}
	out, err := h.settingViews(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) storeSetting(ctx context.Context, c change, by int64, now time.Time) error {
	v := c.value
	if def, _ := config.Lookup(c.key); def.Secret {
		if h.Seal == nil {
			return errors.New("admin: no key to encrypt secret settings")
		}
		sealed, err := h.Seal(v.(string))
		if err != nil {
			return err
		}
		v = sealed
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return h.Store.Settings().Set(ctx, c.key, string(b), by, now)
}

// consistency checks rules across settings.
func consistency(s config.Snapshot) []domain.FieldError {
	var bad []domain.FieldError
	if tz := s.String(config.KeyInstanceTimezone); tz == "Local" || tz == "" {
		bad = append(bad, domain.FieldError{Field: config.KeyInstanceTimezone, Code: "invalid", Message: "an IANA time zone name such as Asia/Tokyo"})
	} else if _, err := time.LoadLocation(tz); err != nil {
		bad = append(bad, domain.FieldError{Field: config.KeyInstanceTimezone, Code: "invalid", Message: "unknown IANA time zone"})
	}
	if s.String(config.KeyAuthSignup) == "open" && s.String(config.KeySMTPHost) == "" {
		bad = append(bad, domain.FieldError{Field: config.KeyAuthSignup, Code: "needs_smtp",
			Message: "open sign-up sends activation e-mail: set smtp.host first"})
	}
	if s.Int(config.KeyUIPollMinS) > s.Int(config.KeyUIPollMaxS) {
		bad = append(bad, domain.FieldError{Field: config.KeyUIPollMinS, Code: "invalid", Message: "must not exceed ui.poll_max_s"})
	}
	if s.Int(config.KeyMonitorAliveMinMinutes) > s.Int(config.KeyMonitorAliveMaxMinutes) {
		bad = append(bad, domain.FieldError{Field: config.KeyMonitorAliveMinMinutes, Code: "invalid", Message: "must not exceed monitor.alive_max_minutes"})
	}
	return bad
}

type smtpTestRequest struct {
	To *string `json:"to"`
}

// deliveryJSON is components/schemas/DeliveryResult.
type deliveryJSON struct {
	OK     bool   `json:"ok"`
	Status int    `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// smtpTest sends a test e-mail with the current settings.
func (h *Handlers) smtpTest(w http.ResponseWriter, r *http.Request, _ httpx.Principal) {
	var in smtpTestRequest
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.To == nil || !auth.ValidEmail(strings.TrimSpace(*in.To)) {
		httpx.WriteError(w, r, domain.Invalid("to", "invalid", "not an e-mail address"))
		return
	}
	if h.Mailer == nil || !h.Mailer.Configured() {
		httpx.WriteJSON(w, http.StatusOK, deliveryJSON{Detail: "SMTP is not configured (smtp.host and smtp.from)"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	name := h.instanceName()
	err := h.Mailer.Send(ctx, mailer.Message{To: []string{strings.TrimSpace(*in.To)},
		Subject: fmt.Sprintf("%s: テストメール / test e-mail", name),
		Text:    fmt.Sprintf("%s からのテストメールです。届いていれば、メールの設定は使えます。\n\nThis is a test e-mail from %s. If it arrived, the e-mail settings work.\n", name, name)})
	if err != nil {
		httpx.WriteJSON(w, http.StatusOK, deliveryJSON{Detail: err.Error()})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, deliveryJSON{OK: true})
}
